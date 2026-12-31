package registry

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/sysx"
)

const (
	HostKindDevice     = "device"
	HostKindGateway    = "gateway"
	HostKindUnassigned = "unassigned"

	SourceManual = "manual"
	SourceAgent  = "agent"

	OutcomeCreated   = "created"
	OutcomeUpdated   = "updated"
	OutcomeUnchanged = "unchanged"

	MaxServicesTotal   = 256
	MaxServicesPerHost = 32
	MaxFileBytes       = 2 << 20
	MaxNameLen         = 64
	MaxPathLen         = 128
	MaxNoteLen         = 160
	MaxExternalKeyLen  = 64
)

var (
	ErrStoreCorrupt       = errors.New("宿主机服务配置损坏，已拒绝修改")
	ErrNotFound           = errors.New("服务记录不存在")
	ErrLimitReached       = errors.New("宿主机服务数量已达上限")
	ErrHostLimitReached   = errors.New("单台宿主机服务数量已达上限")
	ErrInvalidName        = errors.New("服务名称需为 1 到 64 个字符")
	ErrInvalidPort        = errors.New("端口需为 1 到 65535 的整数")
	ErrInvalidProto       = errors.New("协议仅支持 http、https、tcp、udp、ssh 或 smb")
	ErrInvalidPath        = errors.New("路径格式无效，需以 / 开头")
	ErrInvalidNote        = errors.New("备注不能超过 160 个字符")
	ErrInvalidExternalKey = errors.New("外部标识仅支持字母、数字及 . _ : / -")
	ErrInvalidHost        = errors.New("无效的宿主机标识")
	ErrInvalidIP          = errors.New("地址必须为有效的局域网地址")
	ErrHostConflict       = errors.New("该地址存在多台设备冲突，请指定明确 MAC 后重试")
	ErrHostForbidden      = errors.New("当前令牌无权操作该宿主机")
	ErrOwnershipConflict  = errors.New("该服务由管理员或其他令牌维护，当前令牌不可覆盖")
	ErrHostIdentityLocked = errors.New("接口令牌不可修改已有服务的宿主机归属")
	ErrRevisionConflict   = errors.New("服务记录已被更新，请刷新后重试")
	ErrServiceDuplicate   = errors.New("同宿主机已存在相同端口与路径的服务")
	ErrAdminOnly          = errors.New("此操作仅限管理员执行")

	externalKeyRe = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,64}$`)
	validProtos   = map[string]bool{
		"http": true, "https": true, "tcp": true, "udp": true, "ssh": true, "smb": true,
	}
)

type HostRef struct {
	Kind string `json:"kind"`
	MAC  string `json:"mac,omitempty"`
}

func (h HostRef) Key() string {
	switch h.Kind {
	case HostKindGateway:
		return HostKindGateway
	case HostKindDevice:
		return HostKindDevice + ":" + h.MAC
	default:
		return HostKindUnassigned
	}
}

type RegisteredService struct {
	ID           string  `json:"id"`
	ExternalKey  string  `json:"externalKey,omitempty"`
	Host         HostRef `json:"host"`
	IP           string  `json:"ip"`
	Port         int     `json:"port"`
	Proto        string  `json:"proto"`
	Name         string  `json:"name"`
	Path         string  `json:"path,omitempty"`
	Note         string  `json:"note,omitempty"`
	Source       string  `json:"source"`
	UpdatedBy    string  `json:"updatedBy"`
	OwnerTokenID string  `json:"ownerTokenId,omitempty"`
	Revision     int64   `json:"revision"`
	CreatedAt    int64   `json:"createdAt"`
	UpdatedAt    int64   `json:"updatedAt"`
}

type ResolvedService struct {
	RegisteredService
	ResolvedIP         string `json:"resolvedIp,omitempty"`
	HostName           string `json:"hostName,omitempty"`
	IPDrifted          bool   `json:"ipDrifted,omitempty"`
	OpenURL            string `json:"openUrl,omitempty"`
	DuplicateCandidate bool   `json:"duplicateCandidate,omitempty"`
}

type UpsertInput struct {
	ID               string `json:"id,omitempty"`
	ExternalKey      string `json:"externalKey,omitempty"`
	HostKind         string `json:"hostKind,omitempty"`
	MAC              string `json:"mac,omitempty"`
	IP               string `json:"ip,omitempty"`
	Port             int    `json:"port"`
	Proto            string `json:"proto"`
	Name             string `json:"name"`
	Path             string `json:"path,omitempty"`
	Note             string `json:"note,omitempty"`
	ExpectedRevision int64  `json:"expectedRevision,omitempty"`
}

type ListFilter struct {
	HostKind string
	MAC      string
	IP       string
	Query    string
}

type Actor struct {
	IsAdmin      bool
	TokenID      string
	Label        string
	AllowedHosts []string
}

type HostContext struct {
	GatewayIP       string
	GatewayName     string
	IsLANHostIP     func(ip net.IP) bool
	LookupMACByIP   func(ip string) (mac string, conflict bool)
	LookupIPByMAC   func(mac string) string
	LookupNameByMAC func(mac string) string
}

type storeFile struct {
	Services []RegisteredService `json:"services"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	modTime time.Time
	size    int64
	corrupt bool
	items   []RegisteredService
}

func NewStore(dataDir string) *Store {
	s := &Store{}
	if strings.TrimSpace(dataDir) != "" {
		s.path = filepath.Join(dataDir, "host-services.json")
	}
	return s
}

func (s *Store) loadLocked() error {
	if s == nil || s.path == "" {
		return nil
	}
	fi, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.loaded = true
			s.corrupt = false
			s.modTime = time.Time{}
			s.size = 0
			s.items = nil
			return nil
		}
		s.corrupt = true
		return ErrStoreCorrupt
	}
	if s.loaded && !s.corrupt && fi.ModTime().Equal(s.modTime) && fi.Size() == s.size {
		return nil
	}
	if fi.Size() > MaxFileBytes {
		s.corrupt = true
		return ErrStoreCorrupt
	}
	raw, err := os.ReadFile(s.path)
	if err != nil || int64(len(raw)) > MaxFileBytes {
		s.corrupt = true
		return ErrStoreCorrupt
	}
	var f storeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		s.corrupt = true
		return ErrStoreCorrupt
	}
	if len(f.Services) > MaxServicesTotal {
		s.corrupt = true
		return ErrStoreCorrupt
	}
	seen := make(map[string]bool, len(f.Services))
	for _, svc := range f.Services {
		if seen[svc.ID] || !validateStoredService(svc) {
			s.corrupt = true
			return ErrStoreCorrupt
		}
		seen[svc.ID] = true
	}
	s.loaded = true
	s.corrupt = false
	s.modTime = fi.ModTime()
	s.size = fi.Size()
	s.items = f.Services
	return nil
}

func (s *Store) saveLocked(items []RegisteredService) error {
	if s == nil || s.path == "" {
		s.items = items
		return nil
	}
	out, err := json.MarshalIndent(storeFile{Services: items}, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if int64(len(out)) > MaxFileBytes {
		return ErrLimitReached
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if err := sysx.Replace(s.path, out, 0o600, true); err != nil {
		return err
	}
	if fi, statErr := os.Stat(s.path); statErr == nil {
		s.modTime = fi.ModTime()
		s.size = fi.Size()
	}
	s.loaded = true
	s.corrupt = false
	s.items = items
	return nil
}

func newServiceID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "svc_" + hex.EncodeToString(b), nil
}

func (s *Store) List(filter ListFilter, actor Actor, hc HostContext) ([]ResolvedService, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return nil, true, err
	}
	return resolveAndFilter(s.items, filter, actor, hc), false, nil
}

func checkCapacity(items []RegisteredService) error {
	if len(items) > MaxServicesTotal {
		return ErrLimitReached
	}
	perHost := make(map[string]int, len(items))
	for _, svc := range items {
		k := svc.Host.Key()
		if svc.Host.Kind == HostKindUnassigned {
			k += ":" + svc.IP
		}
		perHost[k]++
		if perHost[k] > MaxServicesPerHost {
			return ErrHostLimitReached
		}
	}
	return nil
}

func (s *Store) Upsert(in UpsertInput, actor Actor, hc HostContext, now time.Time) (ResolvedService, string, error) {
	clean, err := validateAndResolveInput(in, actor, hc)
	if err != nil {
		return ResolvedService{}, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return ResolvedService{}, "", err
	}
	idx, err := findUpsertTarget(s.items, clean, in.ExpectedRevision, actor)
	if err != nil {
		return ResolvedService{}, "", err
	}
	next := append([]RegisteredService(nil), s.items...)
	var saved RegisteredService
	outcome := OutcomeCreated
	if idx >= 0 {
		existing := next[idx]
		if serviceContentEqual(existing, clean) {
			return resolveOne(existing, next, hc), OutcomeUnchanged, nil
		}
		effExtKey := existing.ExternalKey
		if clean.ExternalKey != "" {
			effExtKey = clean.ExternalKey
		}
		if err := checkTargetCollisions(next, idx, clean.Host, clean.IP, clean.Port, clean.Proto, clean.Path, effExtKey, actor); err != nil {
			return ResolvedService{}, "", err
		}
		saved = existing
		saved.Host = clean.Host
		saved.IP = clean.IP
		saved.Port = clean.Port
		saved.Proto = clean.Proto
		saved.Name = clean.Name
		saved.Path = clean.Path
		saved.Note = clean.Note
		if clean.ExternalKey != "" {
			saved.ExternalKey = clean.ExternalKey
		}
		saved.UpdatedAt = now.Unix()
		saved.UpdatedBy = actorUpdatedBy(actor)
		saved.Revision++
		next[idx] = saved
		outcome = OutcomeUpdated
	} else {
		id, err := newServiceID()
		if err != nil {
			return ResolvedService{}, "", err
		}
		src := SourceManual
		ownerID := ""
		if !actor.IsAdmin {
			src = SourceAgent
			ownerID = actor.TokenID
		}
		ts := now.Unix()
		saved = RegisteredService{
			ID:           id,
			ExternalKey:  clean.ExternalKey,
			Host:         clean.Host,
			IP:           clean.IP,
			Port:         clean.Port,
			Proto:        clean.Proto,
			Name:         clean.Name,
			Path:         clean.Path,
			Note:         clean.Note,
			Source:       src,
			UpdatedBy:    actorUpdatedBy(actor),
			OwnerTokenID: ownerID,
			Revision:     1,
			CreatedAt:    ts,
			UpdatedAt:    ts,
		}
		next = append(next, saved)
	}
	if err := checkCapacity(next); err != nil {
		return ResolvedService{}, "", err
	}
	sortServices(next)
	if err := s.saveLocked(next); err != nil {
		return ResolvedService{}, "", err
	}
	return resolveOne(saved, next, hc), outcome, nil
}

func (s *Store) Bind(id, hostKind, mac string, expectedRevision int64, actor Actor, hc HostContext, now time.Time) (ResolvedService, error) {
	if !actor.IsAdmin {
		return ResolvedService{}, ErrAdminOnly
	}
	var target HostRef
	switch strings.ToLower(strings.TrimSpace(hostKind)) {
	case HostKindGateway:
		target = HostRef{Kind: HostKindGateway}
	case HostKindDevice:
		norm := auth.NormalizeMAC(mac)
		if norm == "" {
			return ResolvedService{}, ErrInvalidHost
		}
		target = HostRef{Kind: HostKindDevice, MAC: norm}
	default:
		return ResolvedService{}, ErrInvalidHost
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return ResolvedService{}, err
	}
	idx := slices.IndexFunc(s.items, func(svc RegisteredService) bool { return svc.ID == strings.TrimSpace(id) })
	if idx < 0 {
		return ResolvedService{}, ErrNotFound
	}
	existing := s.items[idx]
	if expectedRevision > 0 && existing.Revision != expectedRevision {
		return ResolvedService{}, ErrRevisionConflict
	}
	next := append([]RegisteredService(nil), s.items...)
	existing.Host = target
	if target.Kind == HostKindGateway && hc.GatewayIP != "" {
		existing.IP = hc.GatewayIP
	} else if target.Kind == HostKindDevice && hc.LookupIPByMAC != nil {
		if ip := strings.TrimSpace(hc.LookupIPByMAC(target.MAC)); ip != "" {
			if addr, normIP, ok := canonicalIP(ip); ok && isValidLANAddress(addr, hc) {
				existing.IP = normIP
			}
		}
	}
	if err := checkTargetCollisions(next, idx, existing.Host, existing.IP, existing.Port, existing.Proto, existing.Path, existing.ExternalKey, actor); err != nil {
		return ResolvedService{}, err
	}
	existing.UpdatedBy = actorUpdatedBy(actor)
	existing.UpdatedAt = now.Unix()
	existing.Revision++
	next[idx] = existing
	if err := checkCapacity(next); err != nil {
		return ResolvedService{}, err
	}
	sortServices(next)
	if err := s.saveLocked(next); err != nil {
		return ResolvedService{}, err
	}
	return resolveOne(existing, next, hc), nil
}

func (s *Store) Delete(id string, expectedRevision int64, actor Actor) (RegisteredService, error) {
	if !actor.IsAdmin {
		return RegisteredService{}, ErrAdminOnly
	}
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return RegisteredService{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return RegisteredService{}, err
	}
	idx := slices.IndexFunc(s.items, func(svc RegisteredService) bool { return svc.ID == targetID })
	if idx < 0 {
		return RegisteredService{}, ErrNotFound
	}
	removed := s.items[idx]
	if expectedRevision > 0 && removed.Revision != expectedRevision {
		return RegisteredService{}, ErrRevisionConflict
	}
	next := make([]RegisteredService, 0, len(s.items)-1)
	next = append(next, s.items[:idx]...)
	next = append(next, s.items[idx+1:]...)
	if err := s.saveLocked(next); err != nil {
		return RegisteredService{}, err
	}
	return removed, nil
}

func (s *Store) CountByHost() (total int, byMAC map[string]int, gatewayCount int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return 0, nil, 0
	}
	byMAC = make(map[string]int)
	for _, svc := range s.items {
		total++
		switch svc.Host.Kind {
		case HostKindGateway:
			gatewayCount++
		case HostKindDevice:
			if svc.Host.MAC != "" {
				byMAC[svc.Host.MAC]++
			}
		}
	}
	return total, byMAC, gatewayCount
}

func sortServices(items []RegisteredService) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Host.Key() != items[j].Host.Key() {
			return items[i].Host.Key() < items[j].Host.Key()
		}
		if items[i].Port != items[j].Port {
			return items[i].Port < items[j].Port
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].ID < items[j].ID
	})
}
