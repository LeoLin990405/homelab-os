package sysx

import (
	"os"
	"path/filepath"
	"strings"
)

func cleanInitArg(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, ";")
	s = strings.Trim(s, `"'`)
	s = strings.TrimRight(s, ";")
	return strings.TrimSpace(s)
}

// InitScriptDataDir parses a -data or --data directory argument from an init
// script (such as /etc/init.d/homelab-agent) and returns the cleaned path,
// or "" if the script is missing, unreadable, or specifies no valid path.
func InitScriptDataDir(initPath string) string {
	initPath = strings.TrimSpace(initPath)
	if initPath == "" {
		return ""
	}
	raw, err := os.ReadFile(initPath)
	if err != nil {
		return ""
	}
	var kept strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasSuffix(trimmed, `\`) {
			kept.WriteString(strings.TrimSuffix(trimmed, `\`))
			kept.WriteByte(' ')
			continue
		}
		kept.WriteString(trimmed)
		kept.WriteByte('\n')
	}
	fields := strings.Fields(kept.String())
	for i := 0; i < len(fields); i++ {
		tok := strings.Trim(fields[i], `"'`)
		if tok == "-data" || tok == "--data" {
			if i+1 < len(fields) {
				next := cleanInitArg(fields[i+1])
				if next != "" && next != `\` && !strings.HasPrefix(next, "-") {
					return filepath.Clean(next)
				}
			}
		} else if strings.HasPrefix(tok, "-data=") || strings.HasPrefix(tok, "--data=") {
			_, val, _ := strings.Cut(tok, "=")
			val = cleanInitArg(val)
			if val != "" && !strings.HasPrefix(val, "-") {
				return filepath.Clean(val)
			}
		}
	}
	return ""
}
