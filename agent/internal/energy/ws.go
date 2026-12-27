package energy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	WSDialTimeout  = 4 * time.Second
	BurstMaxWait   = 3500 * time.Millisecond
	BurstIdleWait  = 1800 * time.Millisecond
	BurstSnappy    = 450 * time.Millisecond
	MaxWSFrameSize = 4 << 20
	RFC6455GUID    = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

type DeviceMeta struct {
	IEEEAddr string
	Model    string
	Vendor   string
}

type BurstResult struct {
	BridgeState string
	Devices     map[string]DeviceMeta
	PlugTopics  map[string]map[string]any
}

func dialZ2MWebSocket(ctx context.Context, rawURL string) (net.Conn, *bufio.Reader, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid z2m ws url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, nil, errors.New("z2m ws url must use ws:// or wss://")
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialer := &net.Dialer{Timeout: WSDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, nil, err
	}
	if scheme == "wss" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.SetDeadline(time.Now().Add(WSDialTimeout)); err != nil {
			_ = tlsConn.Close()
			return nil, nil, err
		}
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = tlsConn.Close()
			return nil, nil, err
		}
		conn = tlsConn
	}
	_ = conn.SetDeadline(time.Now().Add(WSDialTimeout))
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(nonce)
	reqPath := u.RequestURI()
	if reqPath == "" {
		reqPath = "/"
	}
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", reqPath, u.Host, secKey)
	if _, err := io.WriteString(conn, req); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	br := bufio.NewReaderSize(conn, 64<<10)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("ws handshake read failed: %w", err)
	}
	if !strings.Contains(statusLine, " 101 ") {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("ws handshake rejected: %s", strings.TrimSpace(statusLine))
	}
	var gotAccept string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		if k, v, ok := strings.Cut(trimmed, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Sec-WebSocket-Accept") {
			gotAccept = strings.TrimSpace(v)
		}
	}
	sum := sha1.Sum([]byte(secKey + RFC6455GUID))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	if gotAccept != wantAccept {
		_ = conn.Close()
		return nil, nil, errors.New("ws handshake Sec-WebSocket-Accept mismatch")
	}
	return conn, br, nil
}

func writeWSControlFrame(conn net.Conn, opcode byte, payload []byte) {
	if len(payload) > 125 {
		payload = payload[:125]
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	frame := make([]byte, 0, 6+len(payload))
	frame = append(frame, 0x80|opcode, 0x80|byte(len(payload)))
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	_, _ = conn.Write(frame)
}

func readWSMessage(conn net.Conn, br *bufio.Reader) ([]byte, error) {
	var msg bytes.Buffer
	inFrag := false
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0f
		masked := (hdr[1] & 0x80) != 0
		n := uint64(hdr[1] & 0x7f)
		switch n {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(ext[:])
		}
		if n > MaxWSFrameSize || uint64(msg.Len())+n > MaxWSFrameSize {
			return nil, errors.New("ws message exceeds size cap")
		}
		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(br, maskKey[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, int(n))
		if n > 0 {
			if _, err := io.ReadFull(br, payload); err != nil {
				return nil, err
			}
			if masked {
				for i := range payload {
					payload[i] ^= maskKey[i%4]
				}
			}
		}
		switch opcode {
		case 8:
			writeWSControlFrame(conn, 8, nil)
			return nil, io.EOF
		case 9:
			writeWSControlFrame(conn, 10, payload)
			continue
		case 10:
			continue
		case 1, 2:
			msg.Reset()
			msg.Write(payload)
			if fin {
				return msg.Bytes(), nil
			}
			inFrag = true
		case 0:
			if !inFrag {
				continue
			}
			msg.Write(payload)
			if fin {
				return msg.Bytes(), nil
			}
		}
	}
}

func JSONFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case float64:
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				return v, true
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				return f, true
			}
		}
	}
	return 0, false
}

func isPowerMeterPayload(m map[string]any) bool {
	if _, ok := JSONFloat(m, "power", "energy"); ok {
		return true
	}
	if _, hasBat := m["battery"]; hasBat {
		return false
	}
	_, hasCur := JSONFloat(m, "current")
	_, hasState := m["state"]
	return hasCur && hasState
}

// FetchZ2MBurst connects to Zigbee2MQTT WebSocket, reads initial retained state/devices/plugs, and closes cleanly.
func FetchZ2MBurst(ctx context.Context, wsURL string) (BurstResult, error) {
	conn, br, err := dialZ2MWebSocket(ctx, wsURL)
	if err != nil {
		return BurstResult{}, err
	}
	defer func() {
		writeWSControlFrame(conn, 8, nil)
		_ = conn.Close()
	}()

	res := BurstResult{
		BridgeState: "unknown",
		Devices:     make(map[string]DeviceMeta),
		PlugTopics:  make(map[string]map[string]any),
	}
	hardDeadline := time.Now().Add(BurstMaxWait)
	if d, ok := ctx.Deadline(); ok && d.Before(hardDeadline) {
		hardDeadline = d
	}
	gotAny, gotState, gotDevices := false, false, false

	for {
		now := time.Now()
		if !now.Before(hardDeadline) {
			break
		}
		deadline := hardDeadline
		if gotAny {
			idle := BurstIdleWait
			if gotState && gotDevices && len(res.PlugTopics) > 0 {
				idle = BurstSnappy
			}
			if cand := now.Add(idle); cand.Before(deadline) {
				deadline = cand
			}
		}
		_ = conn.SetReadDeadline(deadline)
		raw, err := readWSMessage(conn, br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				break
			}
			if gotAny {
				break
			}
			return res, err
		}
		gotAny = true
		var env struct {
			Topic   string          `json:"topic"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || strings.TrimSpace(env.Topic) == "" {
			continue
		}
		topic := strings.TrimSpace(env.Topic)
		switch topic {
		case "bridge/state":
			gotState = true
			parseBridgeState(env.Payload, &res)
		case "bridge/devices":
			gotDevices = true
			parseBridgeDevices(env.Payload, &res)
		default:
			if strings.HasPrefix(topic, "bridge/") || strings.Contains(topic, "/") {
				continue
			}
			var fields map[string]any
			if err := json.Unmarshal(env.Payload, &fields); err != nil || !isPowerMeterPayload(fields) {
				continue
			}
			if res.PlugTopics[topic] == nil {
				res.PlugTopics[topic] = fields
			} else {
				for k, v := range fields {
					res.PlugTopics[topic][k] = v
				}
			}
		}
	}
	if res.BridgeState == "unknown" && len(res.PlugTopics) > 0 {
		res.BridgeState = "online"
	}
	return res, nil
}

func parseBridgeState(raw json.RawMessage, res *BurstResult) {
	var obj struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && strings.TrimSpace(obj.State) != "" {
		res.BridgeState = strings.ToLower(strings.TrimSpace(obj.State))
		return
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
		res.BridgeState = strings.ToLower(strings.TrimSpace(s))
	}
}

func parseBridgeDevices(raw json.RawMessage, res *BurstResult) {
	var devs []struct {
		FriendlyName string `json:"friendly_name"`
		IEEEAddress  string `json:"ieee_address"`
		ModelID      string `json:"model_id"`
		Manufacturer string `json:"manufacturer"`
		Definition   *struct {
			Model  string `json:"model"`
			Vendor string `json:"vendor"`
		} `json:"definition"`
	}
	if err := json.Unmarshal(raw, &devs); err != nil {
		return
	}
	for _, d := range devs {
		fn := strings.TrimSpace(d.FriendlyName)
		if fn == "" {
			continue
		}
		meta := DeviceMeta{
			IEEEAddr: strings.TrimSpace(d.IEEEAddress),
			Model:    strings.TrimSpace(d.ModelID),
			Vendor:   strings.TrimSpace(d.Manufacturer),
		}
		if d.Definition != nil {
			if m := strings.TrimSpace(d.Definition.Model); m != "" {
				meta.Model = m
			}
			if v := strings.TrimSpace(d.Definition.Vendor); v != "" {
				meta.Vendor = v
			}
		}
		res.Devices[fn] = meta
	}
}
