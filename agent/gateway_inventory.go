package main

import (
	"context"
	"errors"
	"strings"
	"time"
)

// uci -X show emits stable section ids, with shell-quoted option/list values.
type inventorySection struct {
	id, kind string
	options  map[string]string
}

func uciWords(value string) ([]string, bool) {
	var words []string
	var b strings.Builder
	var quote rune
	escaped, started := false, false
	for _, r := range value {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
			started = true
		case quote != 0:
			if quote == r {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			started = true
		case r == ' ' || r == '\t':
			if started {
				words = append(words, b.String())
				b.Reset()
				started = false
			}
		default:
			b.WriteRune(r)
			started = true
		}
	}
	if escaped || quote != 0 {
		return nil, false
	}
	if started {
		words = append(words, b.String())
	}
	return words, true
}

func inventoryConfig(data []byte, pkg string) ([]inventorySection, bool) {
	sections := []inventorySection{}
	index := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, valid := strings.CutPrefix(k, pkg+".")
		if !valid || !ok {
			return sections, false
		}
		id, option, hasOption := strings.Cut(k, ".")
		words, valid := uciWords(v)
		if !valid || id == "" {
			return sections, false
		}
		if !hasOption {
			if len(words) != 1 {
				return sections, false
			}
			index[id] = len(sections)
			sections = append(sections, inventorySection{id, words[0], map[string]string{}})
		} else if i, found := index[id]; found {
			sections[i].options[option] = strings.Join(words, " ")
		} else {
			return sections, false
		}
	}
	return sections, true
}

func (g gatewayBridge) inventoryCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	t := g.a.toolbox()
	select {
	case t.inventorySlot <- struct{}{}:
		defer func() { <-t.inventorySlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return t.run(ctx, toolCmd{Class: "probe", Name: name, Args: args, Timeout: 3 * time.Second, MaxOut: 2 << 20})
}

func (g gatewayBridge) inventoryUCI(ctx context.Context, pkg string) ([]inventorySection, error) {
	data, err := g.inventoryCommand(ctx, "uci", "-X", "show", pkg)
	if err != nil {
		return nil, err
	}
	secs, ok := inventoryConfig(data, pkg)
	if !ok {
		return nil, errors.New("UCI 配置无法解析")
	}
	return secs, nil
}
