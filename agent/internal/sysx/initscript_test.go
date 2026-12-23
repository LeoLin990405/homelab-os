package sysx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInitScriptDataDir(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "short flag space separated",
			content: `#!/bin/sh /etc/rc.common
start_service() {
	procd_set_param command /usr/local/bin/homelab-agent -addr :9090 -data /srv/lab/agent/
}
`,
			want: "/srv/lab/agent",
		},
		{
			name:    "long flag equals quoted",
			content: `procd_set_param command /usr/local/bin/homelab-agent --data="/srv/lab/data-dir/" -addr :9090`,
			want:    "/srv/lab/data-dir",
		},
		{
			name:    "short flag equals single quoted with semicolon",
			content: `exec /usr/local/bin/homelab-agent -data='/var/lib/lab-agent/';`,
			want:    "/var/lib/lab-agent",
		},
		{
			name:    "long flag space separated quoted",
			content: `procd_set_param command /usr/local/bin/homelab-agent --data "/srv/lab/sub/../agent"`,
			want:    "/srv/lab/agent",
		},
		{
			name: "ignores commented lines",
			content: `# procd_set_param command /usr/local/bin/homelab-agent -data /srv/commented
procd_set_param command /usr/local/bin/homelab-agent -data /srv/active
`,
			want: "/srv/active",
		},
		{
			name: "handles line continuation backslash",
			content: `procd_set_param command /usr/local/bin/homelab-agent \
  -data \
  /srv/continued/agent
`,
			want: "/srv/continued/agent",
		},
		{
			name:    "rejects flag as missing value",
			content: `procd_set_param command /usr/local/bin/homelab-agent -data -addr :9090`,
			want:    "",
		},
		{
			name:    "rejects empty equals value",
			content: `procd_set_param command /usr/local/bin/homelab-agent --data="" -addr :9090`,
			want:    "",
		},
		{
			name:    "no data flag present",
			content: `#!/bin/sh\necho "no flags here"\n`,
			want:    "",
		},
		{
			name:    "trailing data flag with no argument",
			content: `/usr/local/bin/homelab-agent -data`,
			want:    "",
		},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".init")
			if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write init script: %v", err)
			}
			got := InitScriptDataDir(p)
			if got != tc.want {
				t.Fatalf("InitScriptDataDir() = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("empty and missing paths", func(t *testing.T) {
		if got := InitScriptDataDir(""); got != "" {
			t.Fatalf("empty path = %q, want empty", got)
		}
		if got := InitScriptDataDir(filepath.Join(dir, "does-not-exist")); got != "" {
			t.Fatalf("missing path = %q, want empty", got)
		}
	})
}
