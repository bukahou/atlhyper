package query

import (
	"context"
	"slices"
	"strings"
	"testing"

	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/cluster"
)

func TestLogSources(t *testing.T) {
	client := &querytest.CannedRows{ByText: map[string][][]any{"otel_logs": {
		{"shop", "Deployment/checkout", int64(900), int64(880)}, {"database", "StatefulSet/tidb", int64(300), int64(0)},
	}}}
	got, err := NewStoredDataRepository(client).LogSources(context.Background(), cluster.EnvironmentLogWindow)
	want := []cluster.LogSource{{Namespace: "shop", Workload: "Deployment/checkout", Container: 900, App: 880}, {Namespace: "database", Workload: "StatefulSet/tidb", Container: 300}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	q := client.Queries[0]
	for _, must := range []string{"INTERVAL 900 SECOND", "HAVING fromContainer > 0", "LIMIT 500", "countIf(" + logquery.LogOfContainer + ")"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺 %q：\n%s", must, q)
		}
	}
	if none, err := NewStoredDataRepository(&querytest.CannedRows{}).LogSources(context.Background(), cluster.EnvironmentLogWindow); none == nil || len(none) != 0 || err != nil {
		t.Errorf("查到了、一条都没有要是空切片：%v %v", none, err)
	}
}

// 只读系统表的元数据；读不进来的空值换成 0
func TestStoreUsageQuery(t *testing.T) {
	if n := strings.Count(storeUsageQuery, "ifNull("); n != 4 || strings.Contains(storeUsageQuery, "otel_") {
		t.Errorf("%d 处换成 0：\n%s", n, storeUsageQuery)
	}
}
