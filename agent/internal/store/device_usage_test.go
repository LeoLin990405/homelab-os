package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDeviceDayBytes(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	const mac = "02:00:00:00:1E:04"
	today := time.Date(2026, 12, 17, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	row := func(gran, offset int, id string) ClientTrafficRow {
		return ClientTrafficRow{Granularity: gran, Ts: today.Unix() + int64(offset), ClientMAC: id, ClientIP: "192.0.2.25", ProxyDown: 1, ProxyUp: 2, DirectDown: 4, DirectUp: 8}
	}
	rows := []ClientTrafficRow{row(60, -60, mac), row(60, 0, strings.ToLower(mac)), row(60, 60, mac), row(60, 120, mac), row(3600, 0, mac), row(60, 0, ""), row(60, 0, "02:00:00:00:00:01")}
	if err := s.UpsertTrafficBatch(ctx, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		offset int
		want   int64
	}{{0, 0}, {75, 15}, {120, 30}, {86399, 45}, {86400, 0}} {
		got, err := s.DeviceDayBytes(ctx, today.Add(time.Duration(tc.offset)*time.Second), []string{strings.ToLower(mac), "02:00:00:00:00:02"})
		if err != nil || len(got) != 2 || got[mac] != tc.want || got["02:00:00:00:00:02"] != 0 {
			t.Fatalf("at %d: %+v %v", tc.offset, got, err)
		}
	}
	if _, err := (*Store)(nil).DeviceDayBytes(ctx, today, []string{mac}); err == nil {
		t.Fatal("unavailable metrics reported zero")
	}
}
