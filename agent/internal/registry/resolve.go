package registry

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"unicode"

	"homelab-agent/internal/auth"
)

type cleanedInput struct {
	ID          string
	ExternalKey string
	Host        HostRef
	IP          string
	Port        int
	Proto       string
	Name        string
	Path        string
	Note        string
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func actorAllowsHost(actor Actor, host HostRef) bool {
	if actor.IsAdmin || len(actor.AllowedHosts) == 0 {
		return true
	}
	switch host.Kind {
	case HostKindGateway:
		return slices.Contains(actor.AllowedHosts, auth.HostScopeGateway)
	case HostKindDevice:
		return host.MAC != "" && slices.Contains(actor.AllowedHosts, host.MAC)
	default:
		return false
	}
}

func actorUpdatedBy(actor Actor) string {
	if actor.IsAdmin {
		if strings.TrimSpace(actor.Label) != "" {
			return strings.TrimSpace(actor.Label)
		}
		return "console"
	}
	if strings.TrimSpace(actor.Label) != "" {
		return strings.TrimSpace(actor.Label)
	}
	return actor.TokenID
}

func hasControlOrSpaceRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func cleanServicePath(proto, raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil
	}
	if proto != "http" && proto != "https" {
		return "", ErrInvalidPath
	}
	if len(p) > MaxPathLen || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return "", ErrInvalidPath
	}
	if hasControlOrSpaceRune(p) || strings.ContainsAny(p, "\\@") {
		return "", ErrInvalidPath
	}
	return p, nil
}

func canonicalIP(raw string) (netip.Addr, string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}, "", false
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	return addr, addr.String(), true
}

func isValidLANAddress(addr netip.Addr, hc HostContext) bool {
	if !addr.IsValid() || addr.Zone() != "" || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	if hc.GatewayIP != "" && addr.String() == hc.GatewayIP {
		return true
	}
	if hc.IsLANHostIP != nil {
		return hc.IsLANHostIP(net.IP(addr.AsSlice()))
	}
	return addr.IsPrivate()
}

func resolveInputHost(in UpsertInput, hc HostContext) (HostRef, string, error) {
	kind := strings.ToLower(strings.TrimSpace(in.HostKind))
	rawIP := strings.TrimSpace(in.IP)
	rawMAC := strings.TrimSpace(in.MAC)

	var parsedAddr netip.Addr
	var ipStr string
	if rawIP != "" {
		var ok bool
		parsedAddr, ipStr, ok = canonicalIP(rawIP)
		if !ok || !isValidLANAddress(parsedAddr, hc) {
			return HostRef{}, "", ErrInvalidIP
		}
	}

	if kind == HostKindGateway || (kind == "" && rawMAC == "" && ipStr != "" && hc.GatewayIP != "" && ipStr == hc.GatewayIP) {
		if ipStr == "" {
			ipStr = hc.GatewayIP
		}
		if ipStr == "" {
			return HostRef{}, "", ErrInvalidIP
		}
		if hc.GatewayIP != "" && ipStr != hc.GatewayIP {
			return HostRef{}, "", ErrInvalidIP
		}
		return HostRef{Kind: HostKindGateway}, ipStr, nil
	}

	if kind != "" && kind != HostKindDevice && kind != HostKindUnassigned {
		return HostRef{}, "", ErrInvalidHost
	}
	if kind == HostKindUnassigned && rawMAC != "" {
		return HostRef{}, "", ErrInvalidHost
	}

	if rawMAC != "" {
		norm := auth.NormalizeMAC(rawMAC)
		if norm == "" {
			return HostRef{}, "", ErrInvalidHost
		}
		if ipStr == "" && hc.LookupIPByMAC != nil {
			if resolved := strings.TrimSpace(hc.LookupIPByMAC(norm)); resolved != "" {
				if addr, normIP, ok := canonicalIP(resolved); ok && isValidLANAddress(addr, hc) {
					ipStr = normIP
				}
			}
		}
		if ipStr == "" {
			return HostRef{}, "", ErrInvalidIP
		}
		return HostRef{Kind: HostKindDevice, MAC: norm}, ipStr, nil
	}

	if ipStr == "" {
		return HostRef{}, "", ErrInvalidIP
	}
	if kind == HostKindUnassigned {
		return HostRef{Kind: HostKindUnassigned}, ipStr, nil
	}
	if hc.LookupMACByIP != nil {
		mac, conflict := hc.LookupMACByIP(ipStr)
		if conflict {
			return HostRef{}, "", ErrHostConflict
		}
		if norm := auth.NormalizeMAC(mac); norm != "" {
			return HostRef{Kind: HostKindDevice, MAC: norm}, ipStr, nil
		}
	}
	if kind == HostKindDevice {
		return HostRef{}, "", ErrInvalidHost
	}
	return HostRef{Kind: HostKindUnassigned}, ipStr, nil
}

func validateAndResolveInput(in UpsertInput, actor Actor, hc HostContext) (cleanedInput, error) {
	name := strings.TrimSpace(in.Name)
	if nLen := len([]rune(name)); nLen == 0 || nLen > MaxNameLen || hasControlRune(name) {
		return cleanedInput{}, ErrInvalidName
	}
	if in.Port < 1 || in.Port > 65535 {
		return cleanedInput{}, ErrInvalidPort
	}
	proto := strings.ToLower(strings.TrimSpace(in.Proto))
	if !validProtos[proto] {
		return cleanedInput{}, ErrInvalidProto
	}
	cleanPath, err := cleanServicePath(proto, in.Path)
	if err != nil {
		return cleanedInput{}, err
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > MaxNoteLen || hasControlRune(note) {
		return cleanedInput{}, ErrInvalidNote
	}
	extKey := strings.TrimSpace(in.ExternalKey)
	if extKey != "" && (len(extKey) > MaxExternalKeyLen || !externalKeyRe.MatchString(extKey)) {
		return cleanedInput{}, ErrInvalidExternalKey
	}
	host, ipStr, err := resolveInputHost(in, hc)
	if err != nil {
		return cleanedInput{}, err
	}
	if !actorAllowsHost(actor, host) {
		return cleanedInput{}, ErrHostForbidden
	}
	return cleanedInput{
		ID:          strings.TrimSpace(in.ID),
		ExternalKey: extKey,
		Host:        host,
		IP:          ipStr,
		Port:        in.Port,
		Proto:       proto,
		Name:        name,
		Path:        cleanPath,
		Note:        note,
	}, nil
}

func sameHostIdentity(a HostRef, ipA string, b HostRef, ipB string) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case HostKindGateway:
		return true
	case HostKindDevice:
		return a.MAC == b.MAC
	default:
		return ipA == ipB
	}
}

func canTokenModify(actor Actor, svc RegisteredService) bool {
	if actor.IsAdmin {
		return true
	}
	return svc.Source == SourceAgent && svc.OwnerTokenID != "" && svc.OwnerTokenID == actor.TokenID
}

func findUpsertTarget(items []RegisteredService, clean cleanedInput, expectedRev int64, actor Actor) (int, error) {
	if clean.ID != "" {
		idx := slices.IndexFunc(items, func(svc RegisteredService) bool { return svc.ID == clean.ID })
		if idx < 0 {
			return -1, ErrNotFound
		}
		existing := items[idx]
		if !actor.IsAdmin {
			if !canTokenModify(actor, existing) {
				return -1, ErrOwnershipConflict
			}
			if !sameHostIdentity(existing.Host, existing.IP, clean.Host, clean.IP) {
				return -1, ErrHostIdentityLocked
			}
		}
		if expectedRev > 0 && existing.Revision != expectedRev {
			return -1, ErrRevisionConflict
		}
		return idx, nil
	}

	if clean.ExternalKey != "" {
		for i, existing := range items {
			if existing.ExternalKey == clean.ExternalKey && sameHostIdentity(existing.Host, existing.IP, clean.Host, clean.IP) {
				if !canTokenModify(actor, existing) {
					return -1, ErrOwnershipConflict
				}
				if expectedRev > 0 && existing.Revision != expectedRev {
					return -1, ErrRevisionConflict
				}
				return i, nil
			}
		}
	}

	for i, existing := range items {
		if !sameHostIdentity(existing.Host, existing.IP, clean.Host, clean.IP) {
			continue
		}
		if existing.Port == clean.Port && existing.Proto == clean.Proto && existing.Path == clean.Path {
			if !canTokenModify(actor, existing) {
				return -1, ErrOwnershipConflict
			}
			if !actor.IsAdmin || strings.EqualFold(existing.Name, clean.Name) {
				if expectedRev > 0 && existing.Revision != expectedRev {
					return -1, ErrRevisionConflict
				}
				return i, nil
			}
		}
	}
	return -1, nil
}

func checkTargetCollisions(items []RegisteredService, skipIdx int, host HostRef, ip string, port int, proto, path, extKey string, actor Actor) error {
	for i, other := range items {
		if i == skipIdx {
			continue
		}
		if !sameHostIdentity(other.Host, other.IP, host, ip) {
			continue
		}
		if extKey != "" && other.ExternalKey == extKey {
			if !canTokenModify(actor, other) {
				return ErrOwnershipConflict
			}
			return ErrServiceDuplicate
		}
		if other.Port == port && other.Proto == proto && other.Path == path {
			if !canTokenModify(actor, other) {
				return ErrOwnershipConflict
			}
			return ErrServiceDuplicate
		}
	}
	return nil
}

func validateStoredService(svc RegisteredService) bool {
	if svc.ID == "" || svc.Port < 1 || svc.Port > 65535 || !validProtos[svc.Proto] {
		return false
	}
	name := strings.TrimSpace(svc.Name)
	if nLen := len([]rune(name)); nLen == 0 || nLen > MaxNameLen || hasControlRune(name) {
		return false
	}
	if len([]rune(svc.Note)) > MaxNoteLen || hasControlRune(svc.Note) {
		return false
	}
	if _, err := cleanServicePath(svc.Proto, svc.Path); err != nil {
		return false
	}
	if svc.ExternalKey != "" && (len(svc.ExternalKey) > MaxExternalKeyLen || !externalKeyRe.MatchString(svc.ExternalKey)) {
		return false
	}
	switch svc.Host.Kind {
	case HostKindGateway, HostKindUnassigned:
	case HostKindDevice:
		if auth.NormalizeMAC(svc.Host.MAC) == "" {
			return false
		}
	default:
		return false
	}
	return true
}

func serviceContentEqual(existing RegisteredService, clean cleanedInput) bool {
	extMatches := clean.ExternalKey == "" || existing.ExternalKey == clean.ExternalKey
	return existing.Host == clean.Host &&
		existing.IP == clean.IP &&
		existing.Port == clean.Port &&
		existing.Proto == clean.Proto &&
		existing.Name == clean.Name &&
		existing.Path == clean.Path &&
		existing.Note == clean.Note &&
		extMatches
}

func buildOpenURL(proto, hostIP string, port int, path string) string {
	if (proto != "http" && proto != "https") || hostIP == "" {
		return ""
	}
	host := hostIP
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	defaultPort := (proto == "http" && port == 80) || (proto == "https" && port == 443)
	if defaultPort {
		return fmt.Sprintf("%s://%s%s", proto, host, path)
	}
	return fmt.Sprintf("%s://%s:%d%s", proto, host, port, path)
}

func resolveOne(svc RegisteredService, all []RegisteredService, hc HostContext) ResolvedService {
	out := ResolvedService{RegisteredService: svc}
	switch svc.Host.Kind {
	case HostKindGateway:
		out.ResolvedIP = hc.GatewayIP
		out.HostName = hc.GatewayName
	case HostKindDevice:
		if hc.LookupIPByMAC != nil {
			out.ResolvedIP = strings.TrimSpace(hc.LookupIPByMAC(svc.Host.MAC))
		}
		if hc.LookupNameByMAC != nil {
			out.HostName = strings.TrimSpace(hc.LookupNameByMAC(svc.Host.MAC))
		}
		if out.ResolvedIP != "" && svc.IP != "" && out.ResolvedIP != svc.IP {
			out.IPDrifted = true
		}
	}
	effectiveIP := out.ResolvedIP
	if effectiveIP == "" {
		effectiveIP = svc.IP
	}
	out.OpenURL = buildOpenURL(svc.Proto, effectiveIP, svc.Port, svc.Path)
	for _, other := range all {
		if other.ID != svc.ID && sameHostIdentity(other.Host, other.IP, svc.Host, svc.IP) && other.Port == svc.Port && other.Proto == svc.Proto {
			out.DuplicateCandidate = true
			break
		}
	}
	return out
}

func resolveAndFilter(items []RegisteredService, filter ListFilter, actor Actor, hc HostContext) []ResolvedService {
	wantKind := strings.ToLower(strings.TrimSpace(filter.HostKind))
	wantMAC := auth.NormalizeMAC(filter.MAC)
	wantIP := strings.TrimSpace(filter.IP)
	wantQ := strings.ToLower(strings.TrimSpace(filter.Query))

	out := make([]ResolvedService, 0, len(items))
	for _, svc := range items {
		if !actorAllowsHost(actor, svc.Host) {
			continue
		}
		if wantKind != "" && svc.Host.Kind != wantKind {
			continue
		}
		if wantMAC != "" && (svc.Host.Kind != HostKindDevice || svc.Host.MAC != wantMAC) {
			continue
		}
		resolved := resolveOne(svc, items, hc)
		if wantIP != "" && svc.IP != wantIP && resolved.ResolvedIP != wantIP {
			continue
		}
		if wantQ != "" {
			hay := strings.ToLower(svc.Name + " " + svc.Proto + " " + svc.IP + " " + resolved.ResolvedIP + " " + resolved.HostName + " " + svc.Note)
			if !strings.Contains(hay, wantQ) {
				continue
			}
		}
		out = append(out, resolved)
	}
	return out
}
