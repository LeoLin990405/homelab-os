package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	ConfigDBFilename  = "homelab-config.db"
	MetricsDBFilename = "homelab-metrics.db"

	RetentionDays     = 90
	GranularityMinute = 60
	GranularityHour   = 3600

	CurrentConfigSchemaVersion  = 2
	CurrentMetricsSchemaVersion = 2
)

// ErrSchemaTooNew is returned when a database file on disk was created by a
// newer binary (rollback protection) and cannot be safely opened for writes.
var ErrSchemaTooNew = errors.New("store: database schema version is newer than this binary")

type dbHandle struct {
	path    string
	writeDB *sql.DB
	readDB  *sql.DB
	writeMu sync.Mutex
	closed  bool
}

// Store is the unified dual-SQLite WAL persistence engine for HomeLab OS:
//   - config  (homelab-config.db):  small, synchronous=FULL — devices, policies, firewall, speedtests, settings.
//   - metrics (homelab-metrics.db): high-frequency telemetry, synchronous=NORMAL — self-healing on corruption.
type Store struct {
	dataDir string
	config  *dbHandle
	metrics *dbHandle

	maintMu             sync.Mutex
	lastCompactAt       int64
	recoveredCorruption bool
}

// Stats summarizes live database footprint, schema versions, and per-table row counts.
type Stats struct {
	DataDir              string           `json:"dataDir"`
	ConfigSchemaVersion  int              `json:"configSchemaVersion"`
	MetricsSchemaVersion int              `json:"metricsSchemaVersion"`
	RetentionDays        int              `json:"retentionDays"`
	ConfigSizeBytes      int64            `json:"configSizeBytes"`
	ConfigWALBytes       int64            `json:"configWalBytes"`
	MetricsSizeBytes     int64            `json:"metricsSizeBytes"`
	MetricsWALBytes      int64            `json:"metricsWalBytes"`
	AutoVacuumMode       int              `json:"autoVacuumMode"`
	LastCompactAt        int64            `json:"lastCompactAt"`
	RecoveredCorruption  bool             `json:"recoveredCorruption,omitempty"`
	TableCounts          map[string]int64 `json:"tableCounts"`
}

// Open initializes (or upgrades) both homelab-config.db and homelab-metrics.db.
// If homelab-metrics.db is corrupted, it automatically rotates the corrupt trio
// (keeping at most 1 copy) and rebuilds a fresh metrics DB while leaving config untouched.
func Open(dataDir string) (*Store, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("store: empty dataDir")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir %s: %w", dataDir, err)
	}

	cfgPath := filepath.Join(dataDir, ConfigDBFilename)
	cfgHandle, err := openHandle(cfgPath, true, configMigrations, CurrentConfigSchemaVersion)
	if err != nil {
		return nil, fmt.Errorf("store: open config db: %w", err)
	}

	metPath := filepath.Join(dataDir, MetricsDBFilename)
	recovered := false
	metHandle, err := openHandle(metPath, false, metricsMigrations, CurrentMetricsSchemaVersion)
	if err != nil && isCorruptError(err) {
		rotateCorruptTrio(metPath)
		recovered = true
		metHandle, err = openHandle(metPath, false, metricsMigrations, CurrentMetricsSchemaVersion)
	}
	if err != nil {
		_ = cfgHandle.close()
		return nil, fmt.Errorf("store: open metrics db: %w", err)
	}

	s := &Store{
		dataDir:             dataDir,
		config:              cfgHandle,
		metrics:             metHandle,
		recoveredCorruption: recovered,
	}
	if recovered {
		_ = s.InsertEventsBatch(context.Background(), []EventRow{{
			Ts:          time.Now().Unix(),
			TsMs:        time.Now().UnixMilli(),
			Category:    "system",
			Kind:        "db_recovered",
			EntityID:    MetricsDBFilename,
			Summary:     "检测到遥测库损坏，已自动隔离并重建，配置与策略完好无损",
			PayloadJSON: `{"file":"homelab-metrics.db","action":"rotated_and_rebuilt"}`,
		}})
	}
	return s, nil
}

func openHandle(dbPath string, fullSync bool, migs []migration, maxVersion int) (*dbHandle, error) {
	writeDSN := buildDSN(dbPath, false, fullSync)
	wdb, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, err
	}
	wdb.SetMaxOpenConns(1)
	wdb.SetMaxIdleConns(1)
	wdb.SetConnMaxLifetime(0)

	// Quick integrity check on boot (detects SQLITE_CORRUPT / SQLITE_NOTADB early).
	var checkRes string
	if err := wdb.QueryRow("PRAGMA quick_check(1)").Scan(&checkRes); err != nil {
		_ = wdb.Close()
		return nil, err
	}
	if strings.ToLower(strings.TrimSpace(checkRes)) != "ok" {
		_ = wdb.Close()
		return nil, fmt.Errorf("sqlite corrupt: quick_check=%s", checkRes)
	}

	// Verify auto_vacuum == 2 (INCREMENTAL). On brand-new DBs, putting auto_vacuum
	// first in DSN already sets it to 2; on any pre-existing DB created with 0,
	// apply one-time VACUUM to activate incremental vacuum permanently.
	var av int
	if err := wdb.QueryRow("PRAGMA auto_vacuum").Scan(&av); err == nil && av != 2 {
		if _, err := wdb.Exec("PRAGMA auto_vacuum = INCREMENTAL"); err == nil {
			_, _ = wdb.Exec("VACUUM")
		}
	}

	// Downgrade protection via PRAGMA user_version.
	var userVer int
	if err := wdb.QueryRow("PRAGMA user_version").Scan(&userVer); err != nil {
		_ = wdb.Close()
		return nil, err
	}
	if userVer > maxVersion {
		_ = wdb.Close()
		return nil, fmt.Errorf("%w: db=%d binary=%d (%s)", ErrSchemaTooNew, userVer, maxVersion, filepath.Base(dbPath))
	}

	if err := applyMigrations(wdb, migs, maxVersion); err != nil {
		_ = wdb.Close()
		return nil, err
	}

	// Recommended startup planner refresh (SQLite >=3.46 optimize mask 0x10002).
	_, _ = wdb.Exec("PRAGMA optimize = 0x10002")

	readDSN := buildDSN(dbPath, true, fullSync)
	rdb, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = wdb.Close()
		return nil, err
	}
	rdb.SetMaxOpenConns(2)
	rdb.SetMaxIdleConns(2)
	rdb.SetConnMaxLifetime(5 * time.Minute)
	if err := rdb.Ping(); err != nil {
		_ = rdb.Close()
		_ = wdb.Close()
		return nil, err
	}

	return &dbHandle{
		path:    dbPath,
		writeDB: wdb,
		readDB:  rdb,
	}, nil
}

// buildDSN puts ALL connection-level PRAGMAs directly in the DSN so every new
// or reconnected pool connection inherits identical settings.
// CRITICAL: auto_vacuum(INCREMENTAL) MUST come BEFORE journal_mode(WAL) so new
// database files initialize with auto_vacuum=2 before page 1 is finalized.
func buildDSN(dbPath string, readOnly, fullSync bool) string {
	u := url.URL{
		Scheme: "file",
		Path:   dbPath,
	}
	q := url.Values{}
	if readOnly {
		q.Add("mode", "ro")
		q.Add("_pragma", "busy_timeout(5000)")
		q.Add("_pragma", "query_only(ON)")
		q.Add("_pragma", "cache_size(-1000)")         // 1 MiB per reader conn (<=2 MiB total)
		q.Add("_pragma", "soft_heap_limit(50331648)") // 48 MiB off-heap ceiling
		q.Add("_pragma", "temp_store(FILE)")
	} else {
		q.Add("_txlock", "immediate")
		q.Add("_pragma", "auto_vacuum(INCREMENTAL)")
		q.Add("_pragma", "journal_mode(WAL)")
		if fullSync {
			q.Add("_pragma", "synchronous(FULL)")
		} else {
			q.Add("_pragma", "synchronous(NORMAL)")
		}
		q.Add("_pragma", "busy_timeout(5000)")
		q.Add("_pragma", "foreign_keys(ON)")
		q.Add("_pragma", "cache_size(-4000)")         // 4 MiB writer cache
		q.Add("_pragma", "soft_heap_limit(50331648)") // 48 MiB off-heap ceiling
		q.Add("_pragma", "temp_store(FILE)")
		q.Add("_pragma", "wal_autocheckpoint(400)")
		q.Add("_pragma", "journal_size_limit(67108864)") // 64 MiB max WAL retention
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func isCorruptError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "corrupt") ||
		strings.Contains(msg, "not a database") ||
		strings.Contains(msg, "malformed") ||
		strings.Contains(msg, "file is encrypted") ||
		strings.Contains(msg, "sqlite_notadb")
}

// rotateCorruptTrio renames db / -wal / -shm to <db>.corrupt-<ts> and prunes
// any older corrupt copies so at most one forensic snapshot remains on disk.
func rotateCorruptTrio(dbPath string) {
	dir := filepath.Dir(dbPath)
	base := filepath.Base(dbPath)
	prefix := base + ".corrupt-"
	if entries, err := os.ReadDir(dir); err == nil {
		var old []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) {
				old = append(old, filepath.Join(dir, e.Name()))
			}
		}
		sort.Strings(old)
		for _, p := range old {
			_ = os.Remove(p)
		}
	}
	ts := time.Now().Format("20060102-150405")
	for _, suf := range []string{"", "-wal", "-shm"} {
		src := dbPath + suf
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, fmt.Sprintf("%s.corrupt-%s%s", dbPath, ts, suf))
		}
	}
}

func (h *dbHandle) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if h == nil || h.writeDB == nil {
		return nil
	}
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	if h.closed {
		return sql.ErrConnDone
	}
	tx, err := h.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (h *dbHandle) close() error {
	if h == nil {
		return nil
	}
	h.writeMu.Lock()
	if h.closed {
		h.writeMu.Unlock()
		return nil
	}
	h.closed = true
	// Truncate WAL cleanly on graceful shutdown (skip PRAGMA optimize to avoid shutdown timeout).
	_, _ = h.writeDB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	var firstErr error
	if h.readDB != nil {
		if err := h.readDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if h.writeDB != nil {
		if err := h.writeDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	h.writeMu.Unlock()
	return firstErr
}

// Close flushes both WALs cleanly and closes all pools.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	err1 := s.metrics.close()
	err2 := s.config.close()
	if err1 != nil {
		return err1
	}
	return err2
}

// Stats returns live disk size, WAL size, schema versions, auto_vacuum mode, and table row counts.
func (s *Store) Stats(ctx context.Context) Stats {
	st := Stats{
		DataDir:             s.dataDir,
		RetentionDays:       RetentionDays,
		RecoveredCorruption: s.recoveredCorruption,
		TableCounts:         make(map[string]int64, len(configTableNames)+len(metricsTableNames)),
	}
	if s == nil {
		return st
	}
	if s.config != nil && s.config.readDB != nil {
		if fi, err := os.Stat(s.config.path); err == nil {
			st.ConfigSizeBytes = fi.Size()
		}
		if fi, err := os.Stat(s.config.path + "-wal"); err == nil {
			st.ConfigWALBytes = fi.Size()
		}
		_ = s.config.readDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&st.ConfigSchemaVersion)
		for _, tbl := range configTableNames {
			var n int64
			if err := s.config.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl).Scan(&n); err == nil {
				st.TableCounts[tbl] = n
			}
		}
	}
	if s.metrics != nil && s.metrics.readDB != nil {
		if fi, err := os.Stat(s.metrics.path); err == nil {
			st.MetricsSizeBytes = fi.Size()
		}
		if fi, err := os.Stat(s.metrics.path + "-wal"); err == nil {
			st.MetricsWALBytes = fi.Size()
		}
		_ = s.metrics.readDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&st.MetricsSchemaVersion)
		_ = s.metrics.readDB.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&st.AutoVacuumMode)
		for _, tbl := range metricsTableNames {
			var n int64
			if err := s.metrics.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl).Scan(&n); err == nil {
				st.TableCounts[tbl] = n
			}
		}
	}
	s.maintMu.Lock()
	st.LastCompactAt = s.lastCompactAt
	s.maintMu.Unlock()
	return st
}

// RunMaintenanceLoop runs periodic watermarked rollup, batched 90-day pruning,
// passive WAL checkpointing, and threshold-gated incremental vacuum until ctx cancels.
func (s *Store) RunMaintenanceLoop(ctx context.Context) {
	if s == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(45 * time.Second):
		_, _ = s.Maintain(ctx, time.Now())
	}

	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			_, _ = s.Maintain(ctx, now)
		}
	}
}
