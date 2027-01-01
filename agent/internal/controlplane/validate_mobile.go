package controlplane

import (
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"

	"homelab-agent/internal/auth"
)

var (
	safeDomainRe    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	safePhoneHostRe = regexp.MustCompile(`^[a-zA-Z0-9.-]{1,128}$`)
)

func validatePhoneHostArg(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if len(s) > 136 || strings.ContainsAny(s, " \t\r\n/@?#\\") {
		return errors.New("invalid phoneHost format")
	}
	host := s
	if strings.Contains(s, ":") {
		h, portStr, err := net.SplitHostPort(s)
		if err != nil {
			return errors.New("phoneHost must be host or host:port")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("phoneHost port must be between 1 and 65535")
		}
		host = h
	}
	if host == "" || !safePhoneHostRe.MatchString(host) {
		return errors.New("phoneHost contains unsupported host characters")
	}
	return nil
}

func validateDirectDomainArg(raw string) error {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, ".")
	if d == "" || len(d) > 253 || !safeDomainRe.MatchString(d) {
		return errors.New("domain must be a valid hostname (e.g. douban.com)")
	}
	return nil
}

func mobileSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name:        "mobile.shadowrocket_status",
			Tier:        "L0",
			Scope:       auth.ScopeRead,
			Capability:  "mobile",
			Description: "Inspect iCloud Shadowrocket configuration, rule counts, iPhone Wi-Fi uploader reachability, and optional live split-tunnel verification",
			TimeoutSec:  30,
			validate: func(args map[string]any) error {
				if err := optionalBoolArg(args, "verify"); err != nil {
					return err
				}
				if err := validatePhoneHostArg(strArg(args, "phoneHost")); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:        "mobile.shadowrocket_action",
			Tier:        "L1",
			Scope:       auth.ScopeOps,
			Capability:  "mobile",
			Description: "Manage iPhone Shadowrocket config: push via Wi-Fi uploader, clean duplicate uploads, or add/remove domestic DIRECT domains",
			TimeoutSec:  30,
			validate: func(args map[string]any) error {
				op := strings.ToLower(strArg(args, "op"))
				switch op {
				case "push_wifi", "clean_wifi_dups":
					if strArg(args, "phoneHost") == "" {
						return errors.New("phoneHost is required for Wi-Fi upload operations")
					}
					return validatePhoneHostArg(strArg(args, "phoneHost"))
				case "add_direct_domain", "remove_direct_domain":
					if err := validateDirectDomainArg(strArg(args, "domain")); err != nil {
						return err
					}
					if err := optionalBoolArg(args, "pushWifi"); err != nil {
						return err
					}
					if err := validatePhoneHostArg(strArg(args, "phoneHost")); err != nil {
						return err
					}
					return nil
				default:
					return errors.New("op must be push_wifi, clean_wifi_dups, add_direct_domain, or remove_direct_domain")
				}
			},
		},
	}
}
