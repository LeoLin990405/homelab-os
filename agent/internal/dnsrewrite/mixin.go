package dnsrewrite

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var mixinFilterKey = regexp.MustCompile(`^([ ]+)fake-ip-filter:[ ]*(.*)$`)

func yamlIndent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

type mixinScan struct {
	out            []string
	hadHostsBlock  bool
	hadFilterBlock bool
	inlineEmpty    string
	inlineItems    bool
	filterAt       int
	filterIndent   int
}

func scanMixinLines(mixin []byte) (mixinScan, error) {
	sc := mixinScan{filterAt: -1}
	skip := ""
	inDNS := false
	for _, line := range strings.Split(strings.TrimRight(string(mixin), "\n"), "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case skip != "":
			if trim == skip {
				skip = ""
			}
			continue
		case trim == MixinHostsBegin:
			skip, sc.hadHostsBlock = MixinHostsEnd, true
			continue
		case trim == MixinFilterBegin:
			skip, sc.hadFilterBlock = MixinFilterEnd, true
			continue
		}
		if line != "" && line[0] != ' ' && line[0] != '\t' && line[0] != '#' {
			if strings.HasPrefix(line, "hosts:") {
				return sc, errors.New("mixin 已有手写 hosts，需人工合并")
			}
			inDNS = strings.HasPrefix(line, "dns:")
		}
		if !inDNS {
			sc.out = append(sc.out, line)
			continue
		}
		if m := mixinFilterKey.FindStringSubmatch(line); m != nil {
			if sc.filterAt >= 0 {
				return sc, errors.New("mixin 有多个 fake-ip-filter，需人工处理")
			}
			value := strings.TrimSpace(m[2])
			if i := strings.Index(value, "#"); i == 0 || i > 0 && value[i-1] == ' ' {
				value = strings.TrimSpace(value[:i])
			}
			switch {
			case value == "":
			case strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") && strings.TrimSpace(value[1:len(value)-1]) == "":
				sc.inlineEmpty, line = line, m[1]+"fake-ip-filter:"
			default:
				sc.inlineItems = true
			}
			sc.filterAt, sc.filterIndent = len(sc.out), len(m[1])
		}
		sc.out = append(sc.out, line)
	}
	if skip != "" {
		return sc, errors.New("mixin 标记不完整")
	}
	return sc, nil
}

// RenderMixin replaces the marked hosts block and marked fake-ip-filter entries in Nikki mixin YAML.
func RenderMixin(mixin []byte, entries []DNSRewrite) ([]byte, error) {
	sc, err := scanMixinLines(mixin)
	if err != nil {
		return nil, err
	}
	itemIndent, hasItems := sc.filterIndent+2, false
	if sc.filterAt >= 0 {
		for _, line := range sc.out[sc.filterAt+1:] {
			trim := strings.TrimSpace(line)
			if trim == "" || strings.HasPrefix(trim, "#") {
				continue
			}
			if n := yamlIndent(line); strings.HasPrefix(trim, "-") && n >= sc.filterIndent {
				itemIndent, hasItems = n, true
			}
			break
		}
	}
	if len(entries) == 0 {
		if !sc.hadHostsBlock && !sc.hadFilterBlock {
			return mixin, nil
		}
		if sc.filterAt >= 0 && !hasItems && !sc.inlineItems {
			if sc.inlineEmpty != "" {
				sc.out[sc.filterAt] = sc.inlineEmpty
			} else if sc.hadFilterBlock {
				sc.out[sc.filterAt] = strings.Replace(sc.out[sc.filterAt], "fake-ip-filter:", "fake-ip-filter: []", 1)
			}
		}
		return []byte(strings.Join(sc.out, "\n") + "\n"), nil
	}
	if sc.filterAt < 0 {
		return nil, errors.New("mixin 缺少 dns.fake-ip-filter，需人工处理")
	}
	if sc.inlineItems {
		return nil, errors.New("mixin 的 fake-ip-filter 为行内写法，需人工合并")
	}
	pad := strings.Repeat(" ", itemIndent)
	block := []string{pad + MixinFilterBegin}
	for _, e := range entries {
		block = append(block, pad+"- "+strconv.Quote(e.Domain))
	}
	block = append(block, pad+MixinFilterEnd)
	out := append(sc.out[:sc.filterAt+1], append(block, sc.out[sc.filterAt+1:]...)...)
	out = append(out, MixinHostsBegin, "hosts:")
	for _, e := range entries {
		var ips []string
		for _, ip := range []string{e.A, e.AAAA} {
			if ip != "" {
				ips = append(ips, strconv.Quote(ip))
			}
		}
		out = append(out, "  "+strconv.Quote(e.Domain)+": ["+strings.Join(ips, ", ")+"]")
	}
	out = append(out, MixinHostsEnd)
	return []byte(strings.Join(out, "\n") + "\n"), nil
}
