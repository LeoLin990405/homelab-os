package policy

import (
	"context"
	"math"
	"net"
	"regexp"
	"sort"
	"time"
)

// Only explicit saves from the new editor opt in. A legacy record must never
// acquire a curfew, quota or upload cap just because the gateway upgraded.
const DeviceVersion = 1

var hhmmRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// DevicePolicyRecord holds per-device QoS, schedule, and daily quota settings.
type DevicePolicyRecord struct {
	PolicyVersion   int      `json:"policyVersion,omitempty"`
	MAC             string   `json:"mac"`
	Name            string   `json:"name"`
	IP              string   `json:"ip,omitempty"`
	DownMbps        int      `json:"downMbps"`
	UpMbps          int      `json:"upMbps"`
	ScheduleEnabled bool     `json:"scheduleEnabled"`
	WeekdayStart    string   `json:"weekdayStart"`
	WeekdayEnd      string   `json:"weekdayEnd"`
	WeekendStart    string   `json:"weekendStart"`
	WeekendEnd      string   `json:"weekendEnd"`
	WeeklyMask      []uint32 `json:"weeklyMask,omitempty"`
	DailyQuotaGB    float64  `json:"dailyQuotaGb"`
	QuotaAction     string   `json:"quotaAction"` // "throttle_1m" | "block"
	OverrideUntil   int64    `json:"overrideUntil,omitempty"`
	AppBlocks       []string `json:"appBlocks,omitempty"`
	Enabled         bool     `json:"enabled"`
	UpdatedAt       int64    `json:"updatedAt"`
}

// DeviceControlStore holds persisted device policies and optional fallback rescue owners.
type DeviceControlStore struct {
	// Fallback rescue journal on the data disk. Never considered by PlanDevices.
	ReleaseOwners *map[string]DevicePolicyRecord `json:"releaseOwners,omitempty"`
	AntiRandomMAC bool                           `json:"antiRandomMac"`
	Devices       map[string]DevicePolicyRecord  `json:"devices"`
}

// DeviceRuntime reports the computed effective state for one device policy.
type DeviceRuntime struct {
	State        string `json:"state"`
	Down         int    `json:"downMbps"`
	Up           int    `json:"upMbps"`
	Used         *int64 `json:"usedBytes,omitempty"`
	QuotaUnknown bool   `json:"quotaUnknown,omitempty"`
	Legacy       bool   `json:"legacy,omitempty"`
}

// DevicePlan is the compiled enforcement plan for tc and nftables.
type DevicePlan struct {
	Status    map[string]DeviceRuntime
	Down      map[string]int
	Up        map[string]int
	Blocked   []string
	Until     map[string]int64
	upDirty   bool
	downDirty bool
}

// ScheduledAt reports whether d's curfew schedule is active at now.
func ScheduledAt(d DevicePolicyRecord, now time.Time) bool {
	if !d.ScheduleEnabled {
		return false
	}
	day := (int(now.Weekday()) + 6) % 7
	if len(d.WeeklyMask) == 7 {
		return d.WeeklyMask[day]&(1<<now.Hour()) != 0
	}
	start, end := d.WeekdayStart, d.WeekdayEnd
	if day >= 5 {
		start, end = d.WeekendStart, d.WeekendEnd
	}
	if !hhmmRe.MatchString(start) || !hhmmRe.MatchString(end) {
		return false
	}
	h := now.Format("15:04")
	if start > end {
		return h >= start || h < end
	}
	return h >= start && h < end
}

// ValidDevice reports whether mac is a canonical uppercase non-immune MAC.
func ValidDevice(mac string, t Topology) bool {
	return mac != "" && UpperMAC(mac) == mac && !t.IsImmune(mac)
}

// PlanDevices compiles device records and usage counters into an enforcement plan.
func PlanDevices(devices map[string]DevicePolicyRecord, t Topology, now time.Time, usage map[string]int64) DevicePlan {
	p := DevicePlan{Status: map[string]DeviceRuntime{}, Down: map[string]int{}, Up: map[string]int{}, Until: map[string]int64{}}
	for mac, d := range devices {
		r := DeviceRuntime{State: "inactive"}
		p.Status[mac] = r
		if !d.Enabled || d.MAC != mac || !ValidDevice(mac, t) || d.DownMbps < 0 || d.DownMbps > 2500 || d.UpMbps < 0 || d.UpMbps > 2500 {
			continue
		}
		advanced := d.PolicyVersion == DeviceVersion
		if advanced && ValidateDevice(&d, t) != nil {
			continue
		}
		r.Legacy = !advanced && (d.UpMbps > 0 || d.ScheduleEnabled || d.DailyQuotaGB > 0)
		r.Down = d.DownMbps
		blocked := false
		if advanced {
			r.Up = d.UpMbps
			if d.DailyQuotaGB > 0 {
				n, ok := usage[mac]
				if !ok {
					r.QuotaUnknown = true
				} else {
					r.Used = &n
					if n >= int64(math.Ceil(d.DailyQuotaGB*1e9)) {
						if d.QuotaAction == "block" {
							blocked = true
							r.State = "quota-block"
						} else {
							r.Down = 1
							r.Up = 1
							r.State = "quota-limit"
						}
					}
				}
			}
			if ScheduledAt(d, now) {
				blocked = true
				r.State = "scheduled"
			}
		}
		if d.OverrideUntil > now.Unix() {
			r.State = "override"
			r.Down = 0
			r.Up = 0
			blocked = false
		} else if blocked {
			r.Down = 0
			r.Up = 0
			p.Blocked = append(p.Blocked, mac)
			// A stopped agent cannot strand a terminal. Never renew beyond a local
			// schedule boundary or local midnight, even in non-whole-hour timezones.
			end := time.Date(now.Year(), now.Month(), now.Day(), now.Hour()+1, 0, 0, 0, now.Location())
			if len(d.WeeklyMask) != 7 && r.State == "scheduled" {
				end = time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute()+1, 0, 0, now.Location())
			}
			p.Until[mac] = end.Unix()
		} else if r.State == "inactive" {
			r.State = "ready"
		}
		if r.Down > 0 {
			p.Down[mac] = r.Down
		}
		if r.Up > 0 {
			p.Up[mac] = r.Up
		}
		p.Status[mac] = r
	}
	sort.Strings(p.Blocked)
	return p
}

// PlanDevicesWithQuota queries daily byte usage for quota-bearing devices and
// compiles the resulting DevicePlan.
func PlanDevicesWithQuota(
	ctx context.Context,
	devices map[string]DevicePolicyRecord,
	t Topology,
	now time.Time,
	queryDayBytes func(ctx context.Context, now time.Time, macs []string) (map[string]int64, error),
) DevicePlan {
	var targets []string
	for mac, d := range devices {
		if d.Enabled && d.PolicyVersion == DeviceVersion && d.DailyQuotaGB > 0 && ValidDevice(mac, t) {
			targets = append(targets, mac)
		}
	}
	var usage map[string]int64
	if len(targets) > 0 && queryDayBytes != nil {
		q, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		var err error
		usage, err = queryDayBytes(q, now, targets)
		if err != nil {
			usage = nil
		}
		cancel()
	}
	return PlanDevices(devices, t, now, usage)
}

// DeviceValidationError is a user-facing validation error for device policy inputs.
type DeviceValidationError string

func (e DeviceValidationError) Error() string { return string(e) }

// ValidateGeneric validates a caller's structurally equivalent device record in place.
func ValidateGeneric[D any](d *D, t Topology, toPol func(D) DevicePolicyRecord, fromPol func(DevicePolicyRecord) D) error {
	pd := toPol(*d)
	err := ValidateDevice(&pd, t)
	*d = fromPol(pd)
	return err
}

// ValidateDevice validates and normalizes a DevicePolicyRecord in place.
func ValidateDevice(d *DevicePolicyRecord, t Topology) error {
	d.MAC = UpperMAC(d.MAC)
	if !ValidDevice(d.MAC, t) {
		return ErrImmune
	}
	if d.DownMbps < 0 || d.DownMbps > 2500 || d.UpMbps < 0 || d.UpMbps > 2500 {
		return DeviceValidationError("限速范围为 0 到 2500 Mbps")
	}
	if d.DailyQuotaGB < 0 || d.DailyQuotaGB > 1000 || math.IsNaN(d.DailyQuotaGB) {
		return DeviceValidationError("配额范围为 0 到 1000 GB")
	}
	if d.QuotaAction == "" {
		d.QuotaAction = "throttle_1m"
	}
	if d.QuotaAction != "block" && d.QuotaAction != "throttle_1m" {
		return DeviceValidationError("无效的配额操作")
	}
	if len(d.WeeklyMask) != 0 && len(d.WeeklyMask) != 7 {
		return DeviceValidationError("每周排期需要 7 天")
	}
	for _, m := range d.WeeklyMask {
		if m > 0xffffff {
			return DeviceValidationError("每日排期最多 24 小时")
		}
	}
	for _, v := range []string{d.WeekdayStart, d.WeekdayEnd, d.WeekendStart, d.WeekendEnd} {
		if (v != "" || d.ScheduleEnabled && len(d.WeeklyMask) == 0) && !hhmmRe.MatchString(v) {
			return DeviceValidationError("排期时间需要 HH:MM")
		}
	}
	if len(d.Name) > 256 || len(d.AppBlocks) > 0 {
		return DeviceValidationError("名称过长或不支持应用类别拦截")
	}
	if net.ParseIP(d.IP) == nil {
		d.IP = ""
	}
	return nil
}
