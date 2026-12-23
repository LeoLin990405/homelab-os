package dockerctl

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/httpx"
)

var (
	// ContainerNameRE validates Docker container names accepted by query parameters.
	ContainerNameRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	// ContainerIDRE validates 12..64 lowercase hexadecimal Docker container IDs.
	ContainerIDRE = regexp.MustCompile("^[a-f0-9]{12,64}$")
)

// Protection classifies safety restrictions for a container name.
// locked: the console's own entry point (stop/restart refused).
// guarded: household services (stop/restart need a server-issued confirmation).
func Protection(name string) string {
	switch name {
	case "caddy-tls":
		return "locked"
	case "home-assistant", "go2rtc":
		return "guarded"
	}
	return ""
}

// ActionGuard returns a non-zero HTTP status and reason when a container action must not proceed.
func ActionGuard(r *http.Request, name, action string, confirmed func(r *http.Request, op, target string) bool) (int, string) {
	if action == "start" {
		return 0, ""
	}
	switch Protection(name) {
	case "locked":
		return http.StatusForbidden, "管理入口受保护"
	case "guarded":
		if confirmed == nil || !confirmed(r, "docker."+action, name) {
			return http.StatusPreconditionRequired, "受保护的容器，需要再次确认"
		}
	}
	return 0, ""
}

// AuditAction records a manual container lifecycle action and notes it to avoid duplicate alerts.
func AuditAction(r *http.Request, name, action string, status int, noteAction func(string), recordAudit AuditFunc) {
	if noteAction != nil {
		noteAction(name)
	}
	if recordAudit == nil {
		return
	}
	verb := map[string]string{"start": "启动", "stop": "停止", "restart": "重启"}[action]
	level, summary := "notice", verb+"容器 "+name
	if Protection(name) != "" && action != "start" {
		level = "warn"
	}
	if status >= 400 {
		summary += " 失败"
	}
	recordAudit("operation", level, summary, map[string]string{
		"container": name, "action": action, "status": http.StatusText(status), "client": httpx.ClientIP(r),
	})
}

func clipText(s string, limit int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// EnvKeys strips values from KEY=VALUE environment entries so secrets never leave the router.
func EnvKeys(env []string) []string {
	keys := make([]string, 0, len(env))
	seen := map[string]bool{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		k = clipText(k, 96)
		if k != "" && !seen[k] && len(keys) < 256 {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// HandleInspect returns sanitized container metadata without exposing environment variable values.
func HandleInspect(w http.ResponseWriter, r *http.Request, client *http.Client) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	who, ok := Identify(ctx, client, r.URL.Query().Get("id"))
	if !ok {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "无法确认容器")
		return
	}
	var item struct {
		RestartCount int
		Config       struct{ Env []string }
		State        struct {
			StartedAt string
			Health    *struct{ Status string }
		}
		HostConfig struct {
			RestartPolicy struct{ Name string }
			Privileged    bool
		}
	}
	if err := json.Unmarshal(who.Raw, &item); err != nil {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "容器元数据解析失败")
		return
	}
	out := map[string]any{
		"name": who.Name, "protection": Protection(who.Name), "envKeys": EnvKeys(item.Config.Env),
		"restartPolicy": item.HostConfig.RestartPolicy.Name, "restartCount": item.RestartCount,
		"startedAt": item.State.StartedAt, "privileged": item.HostConfig.Privileged,
	}
	if item.State.Health != nil {
		out["health"] = item.State.Health.Status
	}
	httpx.WriteJSON(w, out)
}
