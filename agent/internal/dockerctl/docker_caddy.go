package dockerctl

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"homelab-agent/internal/httpx"
)

// CaddyRoute describes one site block parsed from a read-only Caddyfile.
type CaddyRoute struct {
	Hosts     []string `json:"hosts"`
	Upstreams []string `json:"upstreams"`
	Imports   []string `json:"imports,omitempty"`
	Kind      string   `json:"kind"` // proxy | static | redirect | other
	Streaming bool     `json:"streaming,omitempty"`
}

// ReadFixedFile reads a regular non-symlink file at path up to limit bytes.
func ReadFixedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	return b, nil
}

// ParseCaddyfile extracts site route summaries and named snippets without exposing secrets.
func ParseCaddyfile(src []byte) (routes []CaddyRoute, snippets []string) {
	depth := 0
	var cur *CaddyRoute
	for _, raw := range strings.Split(string(src), "\n") {
		line := strings.TrimSpace(raw)
		if i := strings.Index(line, "#"); i == 0 || i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		opens := strings.HasSuffix(line, "{")
		head := strings.TrimSpace(strings.TrimSuffix(line, "{"))
		if depth == 0 && opens {
			switch {
			case head == "": // global options
			case strings.HasPrefix(head, "(") && strings.HasSuffix(head, ")"):
				snippets = append(snippets, strings.Trim(head, "()"))
			default:
				cur = &CaddyRoute{Hosts: []string{}, Upstreams: []string{}, Kind: "other"}
				cur.Hosts = append(cur.Hosts, strings.FieldsFunc(head, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })...)
			}
		} else if cur != nil && depth >= 1 {
			f := strings.Fields(head)
			if len(f) > 0 {
				switch f[0] {
				case "reverse_proxy":
					cur.Kind = "proxy"
					for _, up := range f[1:] {
						if !strings.HasPrefix(up, "/") && !strings.HasPrefix(up, "@") && up != "*" {
							cur.Upstreams = append(cur.Upstreams, up)
						}
					}
				case "import":
					if depth == 1 && len(f) > 1 {
						cur.Imports = append(cur.Imports, f[1])
					}
				case "file_server", "root":
					if cur.Kind == "other" {
						cur.Kind = "static"
					}
				case "redir":
					if cur.Kind == "other" {
						cur.Kind = "redirect"
					}
				case "flush_interval":
					cur.Streaming = len(f) > 1 && f[1] == "-1"
				}
			}
		}
		if opens {
			depth++
		}
		if line == "}" && depth > 0 {
			depth--
			if depth == 0 && cur != nil {
				if len(routes) < 200 {
					routes = append(routes, *cur)
				}
				cur = nil
			}
		}
	}
	return routes, snippets
}

var (
	caddyHostName     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	caddyUpstreamName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidCaddyUpstream validates that s is a loopback/private IP or container name with port.
func ValidCaddyUpstream(s string) bool {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return caddyUpstreamName.MatchString(host)
}

// CaddySnippet renders a pasteable Caddyfile reverse_proxy block.
func CaddySnippet(host, upstream string, streaming, useTLSImport bool) string {
	var b strings.Builder
	b.WriteString(host + " {\n")
	if useTLSImport {
		b.WriteString("\timport cf_tls\n")
	}
	if streaming {
		b.WriteString("\treverse_proxy " + upstream + " {\n\t\tflush_interval -1\n\t}\n")
	} else {
		b.WriteString("\treverse_proxy " + upstream + "\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// HandleCaddyRoutes serves read-only Caddyfile routes or generates a validated route snippet.
func HandleCaddyRoutes(w http.ResponseWriter, r *http.Request, caddyPath string) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	src, err := ReadFixedFile(caddyPath, 256<<10)
	if err != nil {
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法读取 Caddy 配置")
		return
	}
	routes, snippets := ParseCaddyfile(src)
	q := r.URL.Query()
	host, upstream := strings.ToLower(strings.TrimSpace(q.Get("host"))), strings.ToLower(strings.TrimSpace(q.Get("upstream")))
	if host == "" && upstream == "" {
		httpx.WriteJSON(w, map[string]any{"routes": routes})
		return
	}
	if !caddyHostName.MatchString(host) || len(host) > 253 {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "域名格式无效")
		return
	}
	if !ValidCaddyUpstream(upstream) {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "上游需为内网地址或容器名加端口")
		return
	}
	for _, rt := range routes {
		for _, h := range rt.Hosts {
			if strings.EqualFold(strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://"), host) {
				httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, "该域名已有路由")
				return
			}
		}
	}
	hasTLS := false
	for _, s := range snippets {
		hasTLS = hasTLS || s == "cf_tls"
	}
	httpx.WriteJSON(w, map[string]any{"snippet": CaddySnippet(host, upstream, q.Get("streaming") == "1", hasTLS), "file": "deploy/Caddyfile"})
}
