package dockerctl

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
)

const (
	// LogMaxLines caps lines emitted per SSE log streaming session.
	LogMaxLines = 5000
	// LogMaxLineLen caps the byte length of each streamed log line.
	LogMaxLineLen = 4096
	// LogMaxDuration caps the lifetime of one SSE log stream.
	LogMaxDuration = 10 * time.Minute
	// LogMaxTail caps the historical tail lines requested from Docker.
	LogMaxTail = 200
	// DefaultLogWriteTimeout bounds a single downstream SSE write/flush.
	DefaultLogWriteTimeout = 10 * time.Second
)

// Every write to the viewer gets its own deadline.
type deadlineWriter struct {
	w       io.Writer
	rc      *http.ResponseController
	timeout time.Duration
}

func (d deadlineWriter) arm() {
	// Not every ResponseWriter has deadlines (tests, wrappers): the stream
	// then relies on the request context alone.
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.timeout))
}

func (d deadlineWriter) Write(p []byte) (int, error) {
	d.arm()
	return d.w.Write(p)
}

// Identity holds a resolved full container ID, name, TTY mode, and raw inspect JSON.
type Identity struct {
	ID   string
	Name string
	Tty  bool
	Raw  json.RawMessage
}

// Identify resolves a short or full container ID to exactly one container before acting on it.
func Identify(ctx context.Context, client *http.Client, id string) (Identity, bool) {
	var out Identity
	if !ContainerIDRE.MatchString(id) || client == nil {
		return out, false
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+id+"/json", nil)
	resp, err := client.Do(req)
	if err != nil {
		return out, false
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var item struct {
		ID, Name string
		Config   struct{ Tty bool }
	}
	if err != nil || resp.StatusCode != 200 || json.Unmarshal(raw, &item) != nil || item.Name == "" ||
		len(item.ID) != 64 || !ContainerIDRE.MatchString(item.ID) || !strings.HasPrefix(item.ID, id) {
		return out, false
	}
	return Identity{ID: item.ID, Name: strings.TrimPrefix(item.Name, "/"), Tty: item.Config.Tty, Raw: raw}, true
}

// Demux decodes Docker's 8-byte multiplexed stdout/stderr framing unless tty is true.
type Demux struct {
	R    io.Reader
	Tty  bool
	left uint32
}

func (d *Demux) Read(p []byte) (int, error) {
	if d.Tty {
		return d.R.Read(p)
	}
	for d.left == 0 {
		var head [8]byte
		if _, err := io.ReadFull(d.R, head[:]); err != nil {
			return 0, err
		}
		if head[0] > 2 || head[1] != 0 || head[2] != 0 || head[3] != 0 {
			return 0, io.ErrUnexpectedEOF
		}
		d.left = binary.BigEndian.Uint32(head[4:])
	}
	if uint32(len(p)) > d.left {
		p = p[:d.left]
	}
	n, err := d.R.Read(p)
	d.left -= uint32(n)
	return n, err
}

// ReadCappedLine reads one line capped at limit bytes, discarding any overflow tail.
func ReadCappedLine(br *bufio.Reader, limit int) (line string, truncated bool, err error) {
	var buf []byte
	for {
		chunk, e := br.ReadSlice('\n')
		if room := limit - len(buf); room > 0 {
			buf = append(buf, chunk[:min(room, len(chunk))]...)
			truncated = truncated || len(chunk) > room
		} else if len(chunk) > 0 {
			truncated = true
		}
		if e == bufio.ErrBufferFull {
			continue
		}
		return strings.ToValidUTF8(strings.TrimRight(string(buf), "\r\n"), "\uFFFD"), truncated, e
	}
}

func trySlot(slot chan struct{}) bool {
	if slot == nil {
		return true
	}
	select {
	case slot <- struct{}{}:
		return true
	default:
		return false
	}
}

// HandleLogStream streams live container logs over SSE with bounded concurrency, line length, and write deadlines.
func HandleLogStream(w http.ResponseWriter, r *http.Request, client *http.Client, logSlots chan struct{}, writeTimeout time.Duration) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "streaming unsupported")
		return
	}
	tail := 100
	if raw := r.URL.Query().Get("tail"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > LogMaxTail {
			httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid tail")
			return
		}
		tail = n
	}
	if !trySlot(logSlots) {
		w.Header().Set("Retry-After", "3")
		httpx.WriteAPIError(w, http.StatusTooManyRequests, httpx.CodeBusy, "同时最多查看 2 路实时日志")
		return
	}
	defer func() {
		if logSlots != nil {
			<-logSlots
		}
	}()

	ctx, cancel := context.WithTimeout(r.Context(), LogMaxDuration)
	defer cancel()
	idCtx, idCancel := context.WithTimeout(ctx, 4*time.Second)
	who, ok := Identify(idCtx, client, r.URL.Query().Get("id"))
	idCancel()
	if !ok {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "无法确认容器")
		return
	}
	// No client timeout: the stream lives until the request context ends,
	// which closes the Docker connection as soon as the viewer leaves.
	stream := &http.Client{Transport: client.Transport}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("http://docker/containers/%s/logs?follow=1&stdout=1&stderr=1&timestamps=1&tail=%d", url.PathEscape(who.ID), tail), nil)
	resp, err := stream.Do(req)
	if err != nil {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "无法读取容器日志")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "无法读取容器日志")
		return
	}
	if writeTimeout <= 0 {
		writeTimeout = DefaultLogWriteTimeout
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	dw := deadlineWriter{w: w, rc: rc, timeout: writeTimeout}
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	out := bufio.NewWriterSize(dw, 16<<10)
	send := func(v any) bool {
		b, _ := json.Marshal(v)
		_, err := fmt.Fprintf(out, "data: %s\n\n", b)
		return err == nil
	}
	flush := func() bool {
		if out.Flush() != nil {
			return false
		}
		dw.arm()
		if rc.Flush() != nil {
			return false
		}
		// An idle upstream must not expire the downstream between batches.
		_ = rc.SetWriteDeadline(time.Time{})
		return true
	}
	if !send(map[string]any{"start": who.Name, "maxLines": LogMaxLines}) || !flush() {
		return
	}
	br := bufio.NewReaderSize(&Demux{R: resp.Body, Tty: who.Tty}, 8<<10)
	end := "closed"
	for lines := 0; ; {
		line, truncated, err := ReadCappedLine(br, LogMaxLineLen)
		if line != "" || err == nil {
			msg := map[string]any{"line": line}
			if truncated {
				msg["truncated"] = true
			}
			if !send(msg) {
				return
			}
			lines++
		}
		if lines >= LogMaxLines {
			end = "limit"
			break
		}
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				end = "timeout"
			}
			break
		}
		// Push to the viewer once Docker has nothing more buffered.
		if br.Buffered() == 0 && !flush() {
			return
		}
	}
	if r.Context().Err() != nil {
		return
	}
	if send(map[string]any{"end": end}) {
		flush()
	}
}
