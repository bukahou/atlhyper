package trace

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// 链路清单（选没选服务都算）、一个接口的都按组筛
func TestQueries_FilterByEnvGroup(t *testing.T) {
	ctx := context.Background()
	scope := apm.ServiceScope{EnvGroup: "dev"}
	conds, _ := sqlpart.ScopeConds(scope)
	want := conds[0]
	for name, call := range map[string]func(r *traceRepository){
		"全部服务的链路": func(r *traceRepository) {
			_, _ = r.ListTraces(ctx, "", scope, "", 0, 50, time.Hour, "", "", "", "", "")
		},
		"一个服务的链路": func(r *traceRepository) {
			_, _ = r.ListTraces(ctx, "checkout", scope, "", 0, 50, time.Hour, "", "", "", "", "")
		},
		"一个接口的耗时分布": func(r *traceRepository) {
			_, _ = r.OperationLatency(ctx, command.QueryTracesParams{Service: "checkout", Operation: "POST /orders", EnvGroup: "dev"}, time.Hour)
		},
	} {
		c := querytest.NewSQLCapture(t)
		call(&traceRepository{client: c})
		if len(c.Queries) != 1 || strings.Count(c.Queries[0], want) != 1 {
			t.Errorf("%s 没按组筛：%v", name, c.Queries)
		}
	}
}
