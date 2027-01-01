package trace

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/apm"
)

// 三个服务都记在同一个工作负载上：是转发来的，服务列表与「服务 → Deployment」都不带落点
func TestForwardedServices_HaveNoPlace(t *testing.T) {
	at := querytest.TestHour
	var services, workloads [][]any
	for _, name := range []string{"cart", "checkout", "orders"} {
		services = append(services, []any{name, "shop", "", "relay", "observability", "Deployment/relay", "relay-1", int64(9), int64(0), 1.0, 1.0, 1.0, 1.0, 1.0, 9.0, 0.01, at, time.Unix(0, 0), []string{}})
		workloads = append(workloads, []any{name, "shop", "", "observability", "relay", at})
	}
	r := &traceRepository{client: &querytest.CannedRows{ByText: map[string][][]any{"AS latestSpan": services, "argMax": workloads}}}
	rows, err := r.ListServices(context.Background(), apm.SnapshotWindow, "", "")
	if err != nil || len(rows) != 3 || rows[0].Pod != "" || rows[0].WorkloadName != "" {
		t.Errorf("服务列表：%+v %v", rows, err)
	}
	seen, err := r.ListServiceWorkloads(context.Background(), time.Hour)
	if err != nil || len(seen) != 0 {
		t.Errorf("服务与 Deployment 的对应：%+v %v", seen, err)
	}
}
