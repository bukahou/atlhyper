package releasecompare

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 接口统计一直查不到、沿用着上一份：几分钟内照用；再久的说的可能是发布之前的占比，当成不知道
func TestOperationsNow_ReusedTooLong(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	id := serviceresolve.TracedIdentity{Namespace: "shop", Name: "checkout"}
	for reused, want := range map[time.Duration]int{0: 1, 5 * time.Minute: 1, 6 * time.Minute: 0} {
		snap := &cluster.ClusterSnapshot{FetchedAt: at, OTel: &cluster.OTelSnapshot{APMOperations: []apm.OperationStats{
			{Namespace: "shop", ServiceName: "checkout", Environment: "prod", OperationName: "GET /orders"},
			{Namespace: "shop", ServiceName: "web", Environment: "prod", OperationName: "GET /"},
		}}}
		if reused > 0 {
			snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalAPMOperations, LastSuccessAt: at.Add(-reused)}}
		}
		if got := len(operationsNow(snap, id, "prod")); got != want {
			t.Errorf("沿用 %s：有 %d 个接口，应为 %d", reused, got, want)
		}
	}
}
