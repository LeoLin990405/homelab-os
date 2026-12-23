package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// ==================== 10. Deduplicated Unified Events (homelab-metrics.db) ====================

type EventRow struct {
	ID          int64
	DedupKey    string // optional; defaults to category|entity|ts_ms|kind for idempotent replay
	Ts          int64
	TsMs        int64
	Category    string // "client" | "audit" | "wan" | "system"
	Kind        string
	EntityID    string
	Summary     string
	PayloadJSON string
}

func (s *Store) InsertEventsBatch(ctx context.Context, events []EventRow) error {
	if s == nil || s.metrics == nil || len(events) == 0 {
		return nil
	}
	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT OR IGNORE INTO events(dedup_key, ts, ts_ms, category, kind, entity_id, summary, payload_json)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range events {
			if e.Ts == 0 && e.TsMs > 0 {
				e.Ts = e.TsMs / 1000
			}
			if e.TsMs == 0 && e.Ts > 0 {
				e.TsMs = e.Ts * 1000
			}
			ent := normEventEntity(e.Category, e.EntityID)
			dk := strings.TrimSpace(e.DedupKey)
			if dk == "" {
				dk = fmt.Sprintf("%s|%s|%d|%s", e.Category, ent, e.TsMs, e.Kind)
			}
			if _, err := stmt.ExecContext(ctx, dk, e.Ts, e.TsMs, e.Category, e.Kind, ent, e.Summary, e.PayloadJSON); err != nil {
				return err
			}
		}
		return nil
	})
}

func normEventEntity(category, entity string) string {
	entity = strings.TrimSpace(entity)
	if category == "client" {
		return strings.ToUpper(entity)
	}
	return entity
}

func (s *Store) QueryEvents(ctx context.Context, category, entityID string, sinceTs int64, limit int) ([]EventRow, error) {
	if s == nil || s.metrics == nil || s.metrics.readDB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	var (
		rows *sql.Rows
		err  error
	)
	entityID = normEventEntity(category, entityID)
	if entityID != "" {
		rows, err = s.metrics.readDB.QueryContext(ctx, `
			SELECT id, COALESCE(dedup_key,''), ts, ts_ms, category, kind, entity_id, summary, payload_json
			FROM events
			WHERE category = ? AND entity_id = ? AND ts >= ?
			ORDER BY ts DESC, id DESC
			LIMIT ?
		`, category, entityID, sinceTs, limit)
	} else {
		rows, err = s.metrics.readDB.QueryContext(ctx, `
			SELECT id, COALESCE(dedup_key,''), ts, ts_ms, category, kind, entity_id, summary, payload_json
			FROM events
			WHERE category = ? AND ts >= ?
			ORDER BY ts DESC, id DESC
			LIMIT ?
		`, category, sinceTs, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		if err := rows.Scan(&e.ID, &e.DedupKey, &e.Ts, &e.TsMs, &e.Category, &e.Kind, &e.EntityID, &e.Summary, &e.PayloadJSON); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
