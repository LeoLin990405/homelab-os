package hardware

import (
	"testing"
	"time"

	"homelab-agent/internal/model"
)

func TestRadioHistoryStoreRecordReloadAndWl16Band(t *testing.T) {
	dir := t.TempDir()
	store := NewRadioHistoryStore(dir)
	now := time.Now().Truncate(5 * time.Minute)
	radios := []model.RadioTelemetry{
		{Iface: "wl0", Band: "5 GHz", NoiseFloorDbm: -96, CoChannelExternal: 1, StrongNeighbors: 2, ClientsCount: 6},
		{Iface: "wl1", Band: "2.4 GHz", NoiseFloorDbm: -91, CoChannelExternal: 4, StrongNeighbors: 7, ClientsCount: 11},
		{Iface: "wl17", Band: "2.4 GHz", NoiseFloorDbm: -91, CoChannelExternal: 4, StrongNeighbors: 7, ClientsCount: 5},
	}
	clients := []RadioClientSample{
		{Online: true, Ifname: "wl0", Band: "5g", SignalDbm: -56},
		{Online: true, Ifname: "wl16", Band: "iot", SignalDbm: -66}, // 5G IoT must map to 5 GHz
		{Online: true, Ifname: "wl1", Band: "2.4g", SignalDbm: -74},
	}
	store.Record(now, radios, clients)
	pts := store.Snapshot()
	if len(pts) != 1 {
		t.Fatalf("got %d points, want 1", len(pts))
	}
	// 5G SNR: (-56 - -96)=40 and (-66 - -96)=30 -> avg 35; 2.4G SNR: (-74 - -91)=17
	if pts[0].Clients5g != 6 || pts[0].Clients24g != 16 || pts[0].AvgSnr5g != 35 || pts[0].AvgSnr24g != 17 || pts[0].WeakClients != 1 {
		t.Fatalf("unexpected point: %+v", pts[0])
	}
	store.Flush()
	reloaded := NewRadioHistoryStore(dir)
	rpts := reloaded.Snapshot()
	if len(rpts) != 1 || rpts[0].AvgSnr5g != 35 || rpts[0].AvgSnr24g != 17 {
		t.Fatalf("expected persisted radio history point on reload, got %+v", rpts)
	}
}
