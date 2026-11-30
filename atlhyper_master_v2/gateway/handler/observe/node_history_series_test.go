package observe

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func TestNodeHistoryFromConcentrator_PressureIOAndNetwork(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	data := buildNodeHistoryFromConcentrator([]cluster.NodeMetricsPoint{{
		Timestamp: at, MemSomePct: 18, DiskReadBps: 30e6, DiskWriteBps: 12e6, NetRxBps: 10e6, NetTxBps: 4.75e6,
	}})
	for key, want := range map[string]float64{"memPressure": 18, "diskIO": 42e6, "network": 14.75e6} {
		if len(data[key]) != 1 || data[key][0].Value != want || data[key][0].Timestamp != "2026-11-30T05:00:00Z" {
			t.Errorf("%s = %+v，want %v", key, data[key], want)
		}
	}
}
