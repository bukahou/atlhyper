package query

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
)

// slowRows 每条查询花 cost 这么久，记下最多同时几条
type slowRows struct {
	cannedRows
	cost          time.Duration
	running, most atomic.Int32
}

func (c *slowRows) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	if n := c.running.Add(1); n > c.most.Load() {
		c.most.Store(n)
	}
	defer c.running.Add(-1)
	time.Sleep(c.cost)
	return c.cannedRows.Query(ctx, q, args...)
}

// 分组之后的几条两条两条地跑；主控自己有请求数时不查那一条（它要把这段时间的全部请求数一遍）
func TestGetErrorGroups_AfterGrouping(t *testing.T) {
	at := testHour
	group := []any{"checkout", "shop", "", "TimeoutError", "POST /pay", "", "", uint64(3), uint64(3), at, at, int32(504), "POST", uint64(0)}
	run := func(noRequests bool) (*slowRows, time.Duration) {
		c := &slowRows{cost: 30 * time.Millisecond, cannedRows: cannedRows{byText: map[string][][]any{"AS from_logs": {group}}}}
		start := time.Now()
		got, err := NewTraceQueryRepository(c).GetErrorGroups(context.Background(), repository.ErrorGroupsQuery{
			From: at.Add(-7 * 24 * time.Hour), To: at.Add(time.Hour), Series: true, BaselineDays: 1, NoRequests: noRequests})
		if err != nil || len(got.Groups) != 1 || got.ServiceRequests == nil {
			t.Fatalf("%v %+v", err, got)
		}
		return c, time.Since(start)
	}
	all, took := run(false)
	if len(all.queries) != 5 || all.most.Load() != errorGroupsParallel {
		t.Errorf("发了 %d 条、最多同时 %d 条", len(all.queries), all.most.Load())
	}
	fewer, tookFewer := run(true)
	if len(fewer.queries) != 4 {
		t.Errorf("不要请求数时发了 %d 条", len(fewer.queries))
	}
	for _, q := range fewer.queries {
		if strings.Contains(q, "GROUP BY ServiceName, ns, env\n") {
			t.Errorf("还在数请求：%s", q)
		}
	}
	t.Logf("每条 30 毫秒：5 条用了 %v，省掉请求数用了 %v（一条接一条要 150 毫秒）", took.Round(time.Millisecond), tookFewer.Round(time.Millisecond))
	if took > 130*time.Millisecond {
		t.Errorf("5 条用了 %v", took)
	}
}
