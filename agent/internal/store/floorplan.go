package store

import (
	"context"
	"fmt"
)

// FloorplanSurveyRow stores one handheld Walk-Test RF measurement in homelab-config.db.
type FloorplanSurveyRow struct {
	ID          string `json:"id"`
	XMm         int    `json:"xMm"`
	YMm         int    `json:"yMm"`
	Band        string `json:"band"`
	UplinkNode  string `json:"uplinkNode"`
	Ifname      string `json:"ifname"`
	SSID        string `json:"ssid"`
	RSSIDbm     int    `json:"rssiDbm"`
	NoiseDbm    int    `json:"noiseDbm"`
	SNRDb       int    `json:"snrDb"`
	TxPowerDbm  int    `json:"txPowerDbm"`
	ClientMAC   string `json:"clientMac"`
	ClientName  string `json:"clientName"`
	SamplesJSON string `json:"samplesJson"`
	APXMm       int    `json:"apXMm"`
	APYMm       int    `json:"apYMm"`
	Stale       bool   `json:"stale"`
	MeasuredAt  int64  `json:"measuredAt"`
}

func (s *Store) ListFloorplanSurveys(ctx context.Context) ([]FloorplanSurveyRow, error) {
	if s == nil || s.config == nil || s.config.readDB == nil {
		return []FloorplanSurveyRow{}, nil
	}
	rows, err := s.config.readDB.QueryContext(ctx, `
		SELECT id, x_mm, y_mm, band, uplink_node, ifname, ssid,
		       rssi_dbm, noise_dbm, snr_db, tx_power_dbm,
		       client_mac, client_name, samples_json,
		       ap_x_mm, ap_y_mm, stale, measured_at
		FROM floorplan_surveys
		ORDER BY measured_at ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list floorplan surveys: %w", err)
	}
	defer rows.Close()

	out := make([]FloorplanSurveyRow, 0, 16)
	for rows.Next() {
		var r FloorplanSurveyRow
		var staleInt int
		if err := rows.Scan(
			&r.ID, &r.XMm, &r.YMm, &r.Band, &r.UplinkNode, &r.Ifname, &r.SSID,
			&r.RSSIDbm, &r.NoiseDbm, &r.SNRDb, &r.TxPowerDbm,
			&r.ClientMAC, &r.ClientName, &r.SamplesJSON,
			&r.APXMm, &r.APYMm, &staleInt, &r.MeasuredAt,
		); err != nil {
			return nil, fmt.Errorf("scan floorplan survey: %w", err)
		}
		r.Stale = staleInt != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate floorplan surveys: %w", err)
	}
	return out, nil
}

func (s *Store) InsertFloorplanSurvey(ctx context.Context, r FloorplanSurveyRow) error {
	if s == nil || s.config == nil || s.config.writeDB == nil {
		return fmt.Errorf("config store not initialized")
	}
	s.config.writeMu.Lock()
	defer s.config.writeMu.Unlock()
	if s.config.closed {
		return fmt.Errorf("config store closed")
	}
	staleInt := 0
	if r.Stale {
		staleInt = 1
	}
	if r.SamplesJSON == "" {
		r.SamplesJSON = "[]"
	}
	_, err := s.config.writeDB.ExecContext(ctx, `
		INSERT INTO floorplan_surveys(
			id, x_mm, y_mm, band, uplink_node, ifname, ssid,
			rssi_dbm, noise_dbm, snr_db, tx_power_dbm,
			client_mac, client_name, samples_json,
			ap_x_mm, ap_y_mm, stale, measured_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`,
		r.ID, r.XMm, r.YMm, r.Band, r.UplinkNode, r.Ifname, r.SSID,
		r.RSSIDbm, r.NoiseDbm, r.SNRDb, r.TxPowerDbm,
		r.ClientMAC, r.ClientName, r.SamplesJSON,
		r.APXMm, r.APYMm, staleInt, r.MeasuredAt,
	)
	if err != nil {
		return fmt.Errorf("insert floorplan survey: %w", err)
	}
	return nil
}

func (s *Store) DeleteFloorplanSurvey(ctx context.Context, id string) (int64, error) {
	if s == nil || s.config == nil || s.config.writeDB == nil {
		return 0, fmt.Errorf("config store not initialized")
	}
	s.config.writeMu.Lock()
	defer s.config.writeMu.Unlock()
	if s.config.closed {
		return 0, fmt.Errorf("config store closed")
	}
	res, err := s.config.writeDB.ExecContext(ctx, `DELETE FROM floorplan_surveys WHERE id = ?`, id)
	if err != nil {
		return 0, fmt.Errorf("delete floorplan survey: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) ClearFloorplanSurveys(ctx context.Context) (int64, error) {
	if s == nil || s.config == nil || s.config.writeDB == nil {
		return 0, fmt.Errorf("config store not initialized")
	}
	s.config.writeMu.Lock()
	defer s.config.writeMu.Unlock()
	if s.config.closed {
		return 0, fmt.Errorf("config store closed")
	}
	res, err := s.config.writeDB.ExecContext(ctx, `DELETE FROM floorplan_surveys`)
	if err != nil {
		return 0, fmt.Errorf("clear floorplan surveys: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) MarkFloorplanSurveysStale(ctx context.Context) (int64, error) {
	if s == nil || s.config == nil || s.config.writeDB == nil {
		return 0, fmt.Errorf("config store not initialized")
	}
	s.config.writeMu.Lock()
	defer s.config.writeMu.Unlock()
	if s.config.closed {
		return 0, fmt.Errorf("config store closed")
	}
	res, err := s.config.writeDB.ExecContext(ctx, `UPDATE floorplan_surveys SET stale = 1 WHERE stale = 0`)
	if err != nil {
		return 0, fmt.Errorf("mark floorplan surveys stale: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
