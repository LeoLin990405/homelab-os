package insights

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"homelab-agent/internal/config"
	_ "modernc.org/sqlite"
)

// FloorplanPresenceSensor describes one occupancy sensor on the floorplan.
type FloorplanPresenceSensor struct {
	ID         string `json:"id"`
	EntityID   string `json:"entityId"`
	Name       string `json:"name"`
	RoomID     string `json:"roomId"`
	RoomLabel  string `json:"roomLabel"`
	Occupied   bool   `json:"occupied"`
	State      string `json:"state"` // "on" | "off" | "unknown" | "unavailable"
	ChangedAt  int64  `json:"changedAt"`
	Lux        *int   `json:"lux,omitempty"`
	BatteryPct *int   `json:"batteryPct,omitempty"`
}

// FloorplanPresenceResponse is the JSON payload returned for floorplan occupancy.
type FloorplanPresenceResponse struct {
	OK        bool                      `json:"ok"`
	Source    string                    `json:"source"`
	UpdatedAt int64                     `json:"updatedAt"`
	Sensors   []FloorplanPresenceSensor `json:"sensors"`
}

// HADeviceLabel holds sanitized display metadata read from Home Assistant storage registries.
type HADeviceLabel struct {
	Name  string `json:"name,omitempty"`
	Room  string `json:"room,omitempty"`
	Model string `json:"model,omitempty"`
}

var reXiaomiOccEntity = regexp.MustCompile(`^binary_sensor\.xiaomi_cn_([a-z0-9_]+?)_[0-9a-z]+_occupancy_status_p_`)

// NormalizeDIDFromEntitySlug converts an HA entity DID slug (e.g. "blt_3_abc") to dotted form.
func NormalizeDIDFromEntitySlug(slug string) string {
	parts := strings.Split(slug, "_")
	if len(parts) >= 3 && parts[0] == "blt" {
		return parts[0] + "." + parts[1] + "." + strings.Join(parts[2:], "_")
	}
	return strings.ReplaceAll(slug, "_", ".")
}

// InferFloorplanRoom resolves a room ID and display label using the site's room mapping rules.
func InferFloorplanRoom(site *config.SiteConfig, entityID, name, area string) (roomID, roomLabel string) {
	if site == nil {
		site = config.Default()
	}
	if entityID != "" {
		if id, lbl, ok := site.MatchRoom(entityID); ok {
			return id, lbl
		}
	}
	if area != "" {
		if id, lbl, ok := site.MatchRoom(area); ok {
			return id, lbl
		}
	}
	if id, lbl, ok := site.MatchRoom(strings.TrimSpace(area + " " + name)); ok {
		return id, lbl
	}
	return "", ""
}

func readRegistryFile(root *os.Root, file string, limit int64, out any) bool {
	f, err := root.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return err == nil && int64(len(data)) <= limit && json.Unmarshal(data, out) == nil
}

func sanitizeRegistryLabel(value string) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	return value
}

// LoadHADeviceLabels reads Xiaomi Home device names and areas from Home Assistant .storage.
func LoadHADeviceLabels(storageDir string) map[string]HADeviceLabel {
	labels := make(map[string]HADeviceLabel)
	if storageDir == "" {
		return labels
	}
	root, err := os.OpenRoot(storageDir)
	if err != nil {
		return labels
	}
	defer root.Close()

	var devices struct {
		Data struct {
			Devices []struct {
				Identifiers [][]string
				Name, Model string
				CustomName  string `json:"name_by_user"`
				Area        string `json:"area_id"`
				Disabled    string `json:"disabled_by"`
			}
		}
	}
	if !readRegistryFile(root, "core.device_registry", 1<<20, &devices) {
		return labels
	}
	rooms := loadHAAreaNames(root)
	for _, d := range devices.Data.Devices {
		if d.Disabled != "" {
			continue
		}
		for _, id := range d.Identifiers {
			if len(id) != 2 || id[0] != "xiaomi_home" || !strings.HasPrefix(id[1], "cn_") {
				continue
			}
			rawDID := strings.TrimPrefix(id[1], "cn_")
			name := sanitizeRegistryLabel(d.CustomName)
			if name == "" {
				name = sanitizeRegistryLabel(d.Name)
			}
			entry := HADeviceLabel{
				Name:  name,
				Room:  rooms[d.Area],
				Model: sanitizeRegistryLabel(d.Model),
			}
			labels[rawDID] = entry
			labels[NormalizeDIDFromEntitySlug(rawDID)] = entry
		}
	}
	return labels
}

func loadHAAreaNames(root *os.Root) map[string]string {
	var areas struct {
		Data struct {
			Areas []struct {
				ID     string `json:"id"`
				AreaID string `json:"area_id"`
				Name   string `json:"name"`
			}
		}
	}
	rooms := make(map[string]string)
	if !readRegistryFile(root, "core.area_registry", 128<<10, &areas) {
		return rooms
	}
	for _, ar := range areas.Data.Areas {
		key := ar.ID
		if key == "" {
			key = ar.AreaID
		}
		if key != "" {
			rooms[key] = sanitizeRegistryLabel(ar.Name)
		}
	}
	return rooms
}

type haMetaEntry struct {
	id       int64
	entityID string
}

type haPresenceMeta struct {
	occMetas        []haMetaEntry
	luxMetaByPrefix map[string]int64
	batMetaByPrefix map[string]int64
}

func openHARecorderDB(dbPath string) (*sql.DB, error) {
	u := &url.URL{Scheme: "file", Path: dbPath}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(1500)")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func discoverPresenceMeta(ctx context.Context, db *sql.DB) (haPresenceMeta, error) {
	metaRows, err := db.QueryContext(ctx, `
		SELECT metadata_id, entity_id
		FROM states_meta
		WHERE entity_id LIKE 'binary_sensor.%occupancy_status%'
		   OR entity_id LIKE 'sensor.%illumination_p_%'
		   OR entity_id LIKE 'sensor.%battery_level_p_%'
	`)
	if err != nil {
		return haPresenceMeta{}, err
	}
	defer metaRows.Close()

	res := haPresenceMeta{
		luxMetaByPrefix: make(map[string]int64),
		batMetaByPrefix: make(map[string]int64),
	}
	for metaRows.Next() {
		var m haMetaEntry
		if err := metaRows.Scan(&m.id, &m.entityID); err != nil {
			continue
		}
		if strings.HasPrefix(m.entityID, "binary_sensor.") && strings.Contains(m.entityID, "occupancy_status") {
			res.occMetas = append(res.occMetas, m)
		} else if strings.HasPrefix(m.entityID, "sensor.") {
			if idx := strings.Index(m.entityID, "_illumination_p_"); idx > 7 {
				res.luxMetaByPrefix[m.entityID[7:idx]] = m.id
			} else if idx := strings.Index(m.entityID, "_battery_level_p_"); idx > 7 {
				res.batMetaByPrefix[m.entityID[7:idx]] = m.id
			}
		}
	}
	return res, nil
}

func readLatestHAState(ctx context.Context, db *sql.DB, metaID int64) (state string, ts int64, ok bool) {
	var st sql.NullString
	var chg, upd sql.NullFloat64
	err := db.QueryRowContext(ctx, `
		SELECT state, last_changed_ts, last_updated_ts
		FROM states
		WHERE metadata_id = ?
		ORDER BY state_id DESC
		LIMIT 1
	`, metaID).Scan(&st, &chg, &upd)
	if err != nil || !st.Valid {
		return "", 0, false
	}
	tsF := upd.Float64
	if chg.Valid && chg.Float64 > 0 {
		tsF = chg.Float64
	}
	return st.String, int64(math.Round(tsF)), true
}

func buildPresenceSensor(ctx context.Context, db *sql.DB, m haMetaEntry, meta haPresenceMeta, labels map[string]HADeviceLabel, site *config.SiteConfig) (FloorplanPresenceSensor, bool) {
	state, changedAt, ok := readLatestHAState(ctx, db, m.id)
	if !ok {
		return FloorplanPresenceSensor{}, false
	}
	did, prefix := "", ""
	if idx := strings.Index(m.entityID, "_occupancy_status"); idx > len("binary_sensor.") {
		prefix = m.entityID[len("binary_sensor."):idx]
	}
	if sub := reXiaomiOccEntity.FindStringSubmatch(m.entityID); len(sub) >= 2 {
		did = NormalizeDIDFromEntitySlug(sub[1])
	}
	lbl := labels[did]
	name := lbl.Name
	if name == "" {
		name = m.entityID
	}
	roomID, roomLabel := InferFloorplanRoom(site, m.entityID, name, lbl.Room)
	if roomLabel == "" {
		roomLabel = lbl.Room
	}
	s := FloorplanPresenceSensor{
		ID:        did,
		EntityID:  m.entityID,
		Name:      name,
		RoomID:    roomID,
		RoomLabel: roomLabel,
		Occupied:  state == "on",
		State:     state,
		ChangedAt: changedAt,
	}
	if s.ID == "" {
		s.ID = m.entityID
	}
	if prefix != "" {
		if luxID, found := meta.luxMetaByPrefix[prefix]; found {
			if lv, _, lok := readLatestHAState(ctx, db, luxID); lok {
				if f, ferr := strconv.ParseFloat(lv, 64); ferr == nil && f >= 0 {
					iv := int(math.Round(f))
					s.Lux = &iv
				}
			}
		}
		if batID, found := meta.batMetaByPrefix[prefix]; found {
			if bv, _, bok := readLatestHAState(ctx, db, batID); bok {
				if f, ferr := strconv.ParseFloat(bv, 64); ferr == nil && f >= 0 && f <= 100 {
					iv := int(math.Round(f))
					s.BatteryPct = &iv
				}
			}
		}
	}
	return s, true
}

// QueryHARecorderPresence reads occupancy, illumination, and battery states from the HA SQLite recorder.
func QueryHARecorderPresence(ctx context.Context, dbPath, storageDir string, site *config.SiteConfig) FloorplanPresenceResponse {
	if site == nil {
		site = config.Default()
	}
	now := time.Now().Unix()
	empty := FloorplanPresenceResponse{OK: false, Source: "ha-recorder", UpdatedAt: now, Sensors: []FloorplanPresenceSensor{}}
	if _, err := os.Stat(dbPath); err != nil {
		return empty
	}

	db, err := openHARecorderDB(dbPath)
	if err != nil {
		return empty
	}
	defer db.Close()

	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	meta, err := discoverPresenceMeta(qctx, db)
	if err != nil {
		return empty
	}
	if len(meta.occMetas) == 0 {
		return FloorplanPresenceResponse{OK: true, Source: "ha-recorder", UpdatedAt: now, Sensors: []FloorplanPresenceSensor{}}
	}

	labels := LoadHADeviceLabels(storageDir)
	sensors := make([]FloorplanPresenceSensor, 0, len(meta.occMetas))
	for _, m := range meta.occMetas {
		if s, ok := buildPresenceSensor(qctx, db, m, meta, labels, site); ok {
			sensors = append(sensors, s)
		}
	}

	sort.Slice(sensors, func(i, j int) bool {
		oi := site.RoomOrder(sensors[i].RoomID)
		oj := site.RoomOrder(sensors[j].RoomID)
		if oi != oj {
			return oi < oj
		}
		return sensors[i].Name < sensors[j].Name
	})

	return FloorplanPresenceResponse{
		OK:        true,
		Source:    "ha-recorder",
		UpdatedAt: now,
		Sensors:   sensors,
	}
}
