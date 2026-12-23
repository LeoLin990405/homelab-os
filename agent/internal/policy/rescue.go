package policy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"html/template"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

// RescueConfig supplies runtime callbacks for the LAN rescue HTTPS listener.
type RescueConfig struct {
	Host            func() string
	Site            func() *config.SiteConfig
	GuardianAlive   func() bool
	GuardianRestore func(safeops.Service) error
}

func (cfg RescueConfig) host() string {
	if cfg.Host != nil {
		if h := cfg.Host(); h != "" {
			return h
		}
	}
	return "127.0.0.1:4443"
}

func (cfg RescueConfig) site() *config.SiteConfig {
	if cfg.Site != nil {
		if s := cfg.Site(); s != nil {
			return s
		}
	}
	return config.Default()
}

// RescueGatewayIP extracts the IP address bound by rescueHost or active site config.
func RescueGatewayIP(rescueHost string, site *config.SiteConfig) string {
	host, _, err := net.SplitHostPort(rescueHost)
	if err == nil && net.ParseIP(host) != nil {
		return host
	}
	if site != nil && site.GatewayIP != "" && net.ParseIP(site.GatewayIP) != nil {
		return site.GatewayIP
	}
	return "127.0.0.1"
}

// rescuePages holds the page per language. Emergencies may start on a device that never opened the
// console, so the browser's language decides.
var rescuePages = map[bool]*template.Template{true: parseRescuePage(true), false: parseRescuePage(false)}

func parseRescuePage(english bool) *template.Template {
	pick := func(zh, en string) string {
		if english {
			return en
		}
		return zh
	}
	note := func(text string) string { return rescueText(english, text) }
	return template.Must(template.New("rescue").Funcs(template.FuncMap{"t": pick, "note": note}).Parse(rescueHTML))
}

func rescueText(english bool, text string) string {
	if en := rescueNotes[text]; english && en != "" {
		return en
	}
	return text
}

// prefersEnglish reports whether the browser gets English: when its most wanted language is
// anything but Chinese. A language refused with q=0 is not used.
func prefersEnglish(r *http.Request) bool {
	best, bestQ := "", 0.0
	refused := map[string]bool{}
	for _, item := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		parts := strings.Split(strings.ToLower(item), ";")
		tag, q := strings.TrimSpace(parts[0]), 1.0
		for _, param := range parts[1:] {
			if v, ok := strings.CutPrefix(strings.TrimSpace(param), "q="); ok {
				if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = n
				}
			}
		}
		if q <= 0 {
			refused[tag] = true
		} else if tag != "" && q > bestQ {
			best, bestQ = tag, q
		}
	}
	switch {
	case strings.HasPrefix(best, "zh"):
		return false
	case strings.HasPrefix(best, "en"):
		return true
	case refused["en"]:
		return false
	case refused["zh"]:
		return true
	default:
		return best != "" && best != "*"
	}
}

var rescueNotes = map[string]string{
	UnsavedLift:          "The change was not saved. Old restrictions may return after a reboot.",
	"变更已失效或正在处理":         "The change is no longer valid or is in progress",
	"还原未完成，请检查状态":        "Revert not finished. Check the status.",
	"管控未运行":              "Control is not running",
	"正在处理另一项变更，请重试":      "Another change is in progress. Try again.",
	"限制已全部解除，管理入口保护未能保留": "All restrictions lifted, but admin access protection could not be kept",
	"限制已全部解除，管理入口保护未能保留；" + UnsavedLift: "All restrictions lifted, but admin access protection could not be kept. The change was not saved. Old restrictions may return after a reboot.",
	"未能确认限制已解除，请返回重试":                   "Could not confirm that restrictions were lifted. Go back and try again.",
}

const rescueHTML = `<!doctype html><html lang="{{t "zh-Hans" "en"}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{t "HomeLab 恢复" "HomeLab Recovery"}}</title><style>body{font:16px system-ui;margin:12vh auto;max-width:26rem;padding:1rem;color-scheme:light dark}h1{font-size:22px}button{border-radius:24px;background:#006fff;color:white;font:inherit;border:0;padding:12px 22px}</style>
<h1>{{t "HomeLab 恢复" "HomeLab Recovery"}}</h1><p>{{t "独立保护" "Independent guard"}} {{if .Alive}}{{t "正常" "OK"}}{{else}}{{t "未就绪" "not ready"}}{{end}}</p>
{{if .Error}}<p>{{t "恢复记录异常，请检查网关" "Recovery record error. Check the gateway."}}</p>{{else if .Change.Manual}}<p>{{t "原配置已写回，服务需人工检查" "Previous config restored. Check the service manually."}}</p>{{else if .Change.Restoring}}<p>{{t "正在还原" "Reverting"}} {{.Change.Name}}</p>{{else if .Change.Ready}}<p>{{.Change.Name}} / {{.Change.Remaining}} {{t "秒" "s"}}</p>
<form action="/undo" method="post"><input type="hidden" name="id" value="{{.Change.ID}}"><button type="submit">{{t "撤销网络变更" "Undo network change"}}</button></form>{{else if .Change.ID}}<p>{{t "正在校验或还原" "Checking or reverting"}} {{.Change.Name}}</p>{{else}}<p>{{t "没有待确认的网络变更" "No pending network change"}}</p>{{end}}
{{if .Ctl.Unknown}}<p>{{t "设备限制状态未知" "Device restriction state unknown"}}</p>{{else if .Ctl.Limits}}<p>{{t "受限设备" "Restricted devices:"}} {{.Ctl.Limits}}{{t " 台" ""}}</p>{{end}}{{if .Ctl.Note}}<p>{{note .Ctl.Note}}</p>{{end}}
{{if or .Ctl.Limits .Ctl.Unknown .Ctl.Note}}<form action="/clear" method="post"><button type="submit">{{t "解除全部设备限制" "Lift all device restrictions"}}</button></form>{{end}}</html>`

// RescueHandler returns the HTTP handler for the local LAN TLS rescue page.
func RescueHandler(s *safeops.Store, cfg RescueConfig) http.Handler {
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Accept-Language")
		w.Header().Set("Referrer-Policy", "no-referrer")
		host := cfg.host()
		addr, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(addr).To4()
		if r.TLS == nil || r.Host != host || !cfg.site().IsLANHostIP(ip) {
			httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "forbidden")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeBusy, "busy")
			return
		}
		if r.URL.Path == "/clear" && r.Method == http.MethodPost {
			RescueClear(w, r, host)
			return
		}
		if r.URL.Path == "/undo" && r.Method == http.MethodPost {
			if r.Header.Get("Origin") != "https://"+host {
				httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "origin")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 512)
			id := r.PostFormValue("id")
			p, err := s.Pending()
			if err != nil || id == "" || id != p.ID || !p.Ready {
				httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), "变更已失效或正在处理"))
				return
			}
			if err = s.Recover(id); err != nil {
				httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), "还原未完成，请检查状态"))
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if r.URL.Path != "/" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		var p safeops.Pending
		var err error
		if s.HasPending() {
			p, err = s.Pending()
		}
		alive := cfg.GuardianAlive != nil && cfg.GuardianAlive()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = rescuePages[prefersEnglish(r)].Execute(w, struct {
			Alive, Error bool
			Change       safeops.Pending
			Ctl          View
		}{alive, err != nil, p, RescueView()})
	})
}

// RescueCert loads or generates a self-signed ECDSA TLS certificate for the rescue IP.
func RescueCert(path, rescueHost string, site *config.SiteConfig) (tls.Certificate, error) {
	gwIP := RescueGatewayIP(rescueHost, site)
	if b, err := safeops.Read(path, 8192); err == nil {
		pair, e := tls.X509KeyPair(b, b)
		if e == nil {
			cert, parseErr := x509.ParseCertificate(pair.Certificate[0])
			if parseErr == nil && time.Until(cert.NotAfter) > 24*time.Hour && cert.VerifyHostname(gwIP) == nil {
				return pair, nil
			}
		}
	}
	k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	sn, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return tls.Certificate{}, e
	}
	def := x509.Certificate{
		SerialNumber: sn,
		// curl on stock OpenWrt (mbedTLS) rejects a certificate without a name.
		Subject:     pkix.Name{CommonName: "HomeLab Rescue"},
		NotBefore:   time.Now().Add(-24 * time.Hour),
		NotAfter:    time.Now().AddDate(1, 0, 0),
		IPAddresses: []net.IP{net.ParseIP(gwIP)},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, e := x509.CreateCertificate(rand.Reader, &def, &def, &k.PublicKey, k)
	if e != nil {
		return tls.Certificate{}, e
	}
	key, e := x509.MarshalECPrivateKey(k)
	if e != nil {
		return tls.Certificate{}, e
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key})...)
	if e = sysx.Replace(path, b, 0o600, true); e != nil {
		return tls.Certificate{}, e
	}
	return tls.X509KeyPair(b, b)
}

// ServeRescue runs the standalone HTTPS rescue listener until ctx is canceled.
func ServeRescue(ctx context.Context, cfg RescueConfig) error {
	if err := os.MkdirAll(safeops.JournalDir, 0o700); err != nil {
		return err
	}
	host := cfg.host()
	pair, err := RescueCert(safeops.JournalDir+"/rescue.pem", host, cfg.site())
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		return err
	}
	srv := &http.Server{
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      28 * time.Second,
		MaxHeaderBytes:    4096,
		IdleTimeout:       5 * time.Second,
		Handler:           RescueHandler(safeops.Installed(cfg.GuardianRestore), cfg),
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	opts := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	if err := srv.Serve(tls.NewListener(listener, opts)); err != http.ErrServerClosed {
		return fmt.Errorf("recovery: %w", err)
	}
	return nil
}
