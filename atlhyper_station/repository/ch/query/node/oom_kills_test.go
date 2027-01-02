package node

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
)

type killsClient struct {
	sdk.ClickHouseClient
	rows  [][5]any // host, ts, value, prev_ts, prev_value
	err   error
	asked int
}

func (c *killsClient) Query(context.Context, string, ...any) (sdk.Rows, error) {
	c.asked++
	return &killRows{rows: c.rows}, c.err
}

type killRows struct {
	sdk.Rows
	rows [][5]any
	at   int
}

func (r *killRows) Next() bool   { r.at++; return r.at <= len(r.rows) }
func (r *killRows) Err() error   { return nil }
func (r *killRows) Close() error { return nil }
func (r *killRows) Scan(dest ...any) error {
	row := r.rows[r.at-1]
	*dest[0].(*string) = row[0].(string)
	*dest[1].(*int64), *dest[3].(*int64) = int64(row[1].(int)), int64(row[3].(int))
	*dest[2].(*float64), *dest[4].(*float64) = row[2].(float64), row[4].(float64)
	return nil
}

// 最近新增几个：第一次采样时已有的不算；重启过从零数起，重启前后新增的都算；没有采样的是不知道
func TestRecentOOMKills(t *testing.T) {
	c := &killsClient{rows: [][5]any{
		{"node-1", 1000, 16.0, 0, 16.0},
		{"node-2", 1000, 16.0, 0, 16.0}, {"node-2", 2000, 18.0, 1985, 16.0}, {"node-2", 3000, 19.0, 2985, 18.0},
		{"node-3", 4000, 5.0, 0, 5.0}, {"node-3", 5000, 7.0, 4985, 5.0}, {"node-3", 6000, 0.0, 5985, 7.0}, {"node-3", 7000, 9.0, 6985, 0.0},
		{"node-4", 1000, 5.0, 0, 5.0}, {"node-4", 2000, 3.0, 1000, 5.0},
	}}
	r := &metricsRepository{client: c}
	for host, want := range map[string]int64{"node-1": 0, "node-2": 3, "node-3": 11, "node-4": 3} {
		got := r.recentOOMKills(t.Context(), host)
		if got == nil || got.Count != want {
			t.Errorf("%s：%+v，应为 %d 个", host, got, want)
		}
	}
	if from := r.recentOOMKills(t.Context(), "node-3").From; !from.Equal(time.Unix(4000, 0)) {
		t.Errorf("从哪一刻算起：%s", from)
	}
	if got := r.recentOOMKills(t.Context(), "node-9"); got != nil {
		t.Errorf("没有采样的应为不知道：%+v", got)
	}
	if c.asked != 1 {
		t.Errorf("所有节点共用一次查询，实际查了 %d 次", c.asked)
	}
}

// 查失败是不知道，不当成没有；过 oomKillsTTL 才再试
func TestRecentOOMKills_QueryFailed(t *testing.T) {
	c := &killsClient{err: errors.New("timeout")}
	r := &metricsRepository{client: c}
	for range 2 {
		if got := r.recentOOMKills(t.Context(), "node-1"); got != nil {
			t.Errorf("查失败：%+v", got)
		}
	}
	if c.asked != 1 {
		t.Errorf("查失败后马上又查了：%d 次", c.asked)
	}
}

// 读到了上限：后面的没读到，数出来的会少，按不知道处理并留一条日志；正好差一行的照常算
func TestRecentOOMKills_RowsCut(t *testing.T) {
	rowsOf := func(n int) [][5]any {
		rows := [][5]any{{"node-1", 1000, 0.0, 0, 0.0}}
		for i := 1; i < n; i++ {
			rows = append(rows, [5]any{"node-1", 1000 + i, float64(i), 999 + i, float64(i - 1)})
		}
		return rows
	}
	var warned bytes.Buffer
	logger.SetExport(slog.NewTextHandler(&warned, &slog.HandlerOptions{Level: slog.LevelWarn}))
	defer logger.SetExport(nil)
	full := &metricsRepository{client: &killsClient{rows: rowsOf(maxOOMKillRows)}}
	if got := full.recentOOMKills(t.Context(), "node-1"); got != nil {
		t.Errorf("读到上限应为不知道：%+v", got)
	}
	if !strings.Contains(warned.String(), "level=WARN") {
		t.Errorf("读到上限要留一条 WARN：%q", warned.String())
	}
	whole := &metricsRepository{client: &killsClient{rows: rowsOf(maxOOMKillRows - 1)}}
	if got := whole.recentOOMKills(t.Context(), "node-1"); got == nil || got.Count != maxOOMKillRows-2 {
		t.Errorf("没到上限照常算：%+v", got)
	}
}

func TestOOMKillsQuery_Cheap(t *testing.T) {
	q := oomKillsQuery(oomKillsWindow)
	for _, want := range []string{"MetricName = 'node_vmstat_oom_kill'", "INTERVAL 86400 SECOND", "LIMIT 20000"} {
		if !strings.Contains(q, want) {
			t.Errorf("缺 %q", want)
		}
	}
}
