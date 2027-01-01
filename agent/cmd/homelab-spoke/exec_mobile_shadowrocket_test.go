package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleShadowrocketConf = `# Homelab iPhone Shadowrocket v2.2
[General]
dns-server = system, 223.5.5.5
dns-direct-system = true
dns-direct-fallback-proxy = false
ipv6 = false

[Proxy Group]
AGY 远程稳线 = select, AGY 稳线选优, PROXY, policy-regex-filter=(?i)(BWG|Reality)
AGY 稳线选优 = url-test, url=https://www.gstatic.com/generate_204, interval=900, timeout=5, tolerance=250, policy-regex-filter=(?i)(BWG|Reality)

[Rule]
AND,((PROTOCOL,UDP),(DEST-PORT,443),(DOMAIN-SUFFIX,antigravity.google)),REJECT-NO-DROP
AND,((PROTOCOL,UDP),(DEST-PORT,443),(DOMAIN-SUFFIX,googleapis.com)),REJECT-NO-DROP
AND,((PROTOCOL,UDP),(DEST-PORT,443),(DOMAIN-SUFFIX,google.com)),REJECT-NO-DROP
AND,((PROTOCOL,UDP),(DEST-PORT,443),(DOMAIN-SUFFIX,anthropic.com)),REJECT-NO-DROP
AND,((PROTOCOL,UDP),(DEST-PORT,443),(DOMAIN-SUFFIX,openai.com)),REJECT-NO-DROP
IP-CIDR,198.51.100.10/32,DIRECT,no-resolve
DOMAIN-SUFFIX,ts.net,DIRECT
DOMAIN-SUFFIX,antigravity.google,AGY 远程稳线
DOMAIN-SUFFIX,gemini.google.com,AI 专线
DOMAIN-SUFFIX,weixin.qq.com,DIRECT

# 完整 10 万+ 国内域名
RULE-SET,https://example.invalid/direct.txt,DIRECT
GEOIP,CN,DIRECT
FINAL,代理出口
`

func TestParseAndMutateShadowrocketConfig(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, shadowrocketConfName)
	if err := os.WriteFile(confPath, []byte(sampleShadowrocketConf), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := parseShadowrocketConfig(confPath)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if !cfg.Exists || cfg.Version != "v2.2" || !cfg.DNSDirectSystem || cfg.DNSDirectFallbackProxy || !cfg.IPv6Disabled {
		t.Fatalf("unexpected general parse: %+v", cfg)
	}
	if len(cfg.Groups) != 2 || cfg.Groups[1].IntervalSec != 900 || cfg.Groups[1].ToleranceMs != 250 {
		t.Fatalf("unexpected groups parse: %+v", cfg.Groups)
	}
	if cfg.QuicRejectCount != 5 || cfg.AGYRuleCount != 1 || cfg.AIRuleCount != 1 || !cfg.HasGeoIPCN {
		t.Fatalf("unexpected rule counts: %+v", cfg)
	}
	if len(cfg.DirectPublicIPs) != 1 || cfg.DirectPublicIPs[0] != "198.51.100.10" {
		t.Fatalf("unexpected direct public IPs: %+v", cfg.DirectPublicIPs)
	}

	checks := runStaticConfigChecks(cfg)
	for _, c := range checks {
		if c.Status != "pass" {
			t.Fatalf("expected static check %s to pass, got %+v", c.ID, c)
		}
	}

	changed, err := mutateShadowrocketDirectDomain(confPath, "douban.com", true)
	if err != nil || !changed {
		t.Fatalf("expected add to succeed: changed=%v err=%v", changed, err)
	}
	changedAgain, err := mutateShadowrocketDirectDomain(confPath, "douban.com", true)
	if err != nil || changedAgain {
		t.Fatalf("expected idempotent add: changed=%v err=%v", changedAgain, err)
	}

	if _, err := mutateShadowrocketDirectDomain(confPath, "ts.net", false); err == nil {
		t.Fatal("expected protected domain removal to fail")
	}
	removed, err := mutateShadowrocketDirectDomain(confPath, "douban.com", false)
	if err != nil || !removed {
		t.Fatalf("expected remove to succeed: removed=%v err=%v", removed, err)
	}
}

func TestShadowrocketWiFiUploadAndDedup(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, shadowrocketConfName)
	if err := os.WriteFile(confPath, []byte(sampleShadowrocketConf), 0o644); err != nil {
		t.Fatal(err)
	}

	files := []map[string]any{
		{"path": "/homelab-ai-split-v2.conf-old.db", "name": shadowrocketUploadFilename, "size": 100, "date": "2027-01-01 00:00", "allow_delete": true},
	}
	deleted := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			_ = json.NewEncoder(w).Encode(files)
		case "/upload":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			files = append(files, map[string]any{
				"path": "/homelab-ai-split-v2.conf-new.db", "name": shadowrocketUploadFilename, "size": 200, "date": "2027-01-01 01:00", "allow_delete": true,
			})
			w.WriteHeader(http.StatusOK)
		case "/delete":
			_ = r.ParseForm()
			p := r.FormValue("path")
			deleted = append(deleted, p)
			next := files[:0]
			for _, f := range files {
				if f["path"] != p {
					next = append(next, f)
				}
			}
			files = next
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	res, err := uploadShadowrocketToWiFi(context.Background(), confPath, u.Host)
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	if res["cleanedOld"] != 1 || len(deleted) != 1 || !strings.HasSuffix(deleted[0], "-old.db") {
		t.Fatalf("expected old duplicate deleted, got res=%+v deleted=%v", res, deleted)
	}
	wifi := res["wifi"].(srWiFiStatus)
	if !wifi.Reachable || !wifi.HasTargetConfig || wifi.DuplicateTargets != 0 {
		t.Fatalf("unexpected post-upload wifi status: %+v", wifi)
	}
}
