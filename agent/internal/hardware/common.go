package hardware

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/httpx"
)

var (
	cstZone  = time.FixedZone("Asia/Shanghai", 8*3600)
	macRegex = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
)

// ToolCmd describes a bounded external command executed by the host toolbox.
type ToolCmd struct {
	Class   string
	Name    string
	Args    []string
	Timeout time.Duration
	MaxOut  int
}

// ToolExecFunc executes a bounded ToolCmd.
type ToolExecFunc func(context.Context, ToolCmd) ([]byte, error)

// Sentinel errors mapped from the host command runner.
var (
	ErrToolTimeout     = errors.New("执行超时，已停止")
	ErrToolBusy        = errors.New("同类任务正在运行")
	ErrToolOverflow    = errors.New("输出超出上限，已停止")
	ErrToolUnavailable = errors.New("诊断任务环境不可用")
)

// MapToolErr maps host sentinel errors to hardware package sentinel errors.
func MapToolErr(err, busy, timeout, unavailable, overflow error) error {
	switch err {
	case nil:
		return nil
	case busy:
		return ErrToolBusy
	case timeout:
		return ErrToolTimeout
	case unavailable:
		return ErrToolUnavailable
	case overflow:
		return ErrToolOverflow
	default:
		return err
	}
}

// ReadAttr reads up to 512 bytes from a sysfs attribute file and trims whitespace.
// sysfs reports a page-sized length even for two-byte attributes.
func ReadAttr(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	var buf [512]byte
	n, _ := f.Read(buf[:])
	_ = f.Close()
	return strings.TrimSpace(string(buf[:n]))
}

// ReadTrim reads a small file and returns its trimmed string content.
func ReadTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ReadSysfsInt reads an integer attribute from sysfs.
func ReadSysfsInt(path string) (int, bool) {
	v, err := strconv.Atoi(ReadAttr(path))
	if err != nil {
		return 0, false
	}
	return v, true
}

// WriteSysfsInt writes an integer attribute to sysfs.
func WriteSysfsInt(path string, val int) error {
	return os.WriteFile(path, []byte(strconv.Itoa(val)+"\n"), 0o644)
}

// ClipText trims invalid UTF-8 and caps a string at limit runes.
func ClipText(s string, limit int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// IsSubpath reports whether target equals base or lies strictly beneath base.
func IsSubpath(base, target string) bool {
	if base == "" {
		return false
	}
	if target == base {
		return true
	}
	prefix := base
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix += string(os.PathSeparator)
	}
	return strings.HasPrefix(target, prefix)
}

// TrySlot performs a non-blocking acquire on a buffered semaphore channel.
func TrySlot(slot chan struct{}) bool {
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

// WriteBusy responds with HTTP 429 Too Many Requests and a Retry-After header.
func WriteBusy(w http.ResponseWriter, msg string) {
	w.Header().Set("Retry-After", "3")
	httpx.WriteAPIError(w, http.StatusTooManyRequests, httpx.CodeBusy, msg)
}
