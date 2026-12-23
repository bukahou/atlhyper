package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 曲线每个点是那一个时间桶里的请求（不是滚动窗口）；点数随范围变粗：服务详情 60–180 个点，服务列表的迷你曲线不超过约 30 个（桶长取整）
func TestSeriesStep(t *testing.T) {
	for _, c := range []struct {
		span         time.Duration
		detail, list int64
	}{
		{15 * time.Minute, 60, 60},
		{time.Hour, 60, 120},
		{24 * time.Hour, 900, 3600},
		{7 * 24 * time.Hour, 3600, 21600},
	} {
		sec := int64(c.span.Seconds())
		if got := apm.DetailSeriesStep(sec); got != c.detail {
			t.Errorf("详情 %v：步长 %d，want %d", c.span, got, c.detail)
		}
		if got := apm.ListSeriesStep(sec); got != c.list {
			t.Errorf("列表 %v：步长 %d，want %d", c.span, got, c.list)
		}
	}
}

// 每秒请求数按桶在时间窗里实际覆盖的秒数算：头尾两个只覆盖一部分的桶不显得「流量掉了」
func TestBucketSeconds_PartialEdges(t *testing.T) {
	from := time.Date(2026, 12, 4, 0, 0, 30, 0, time.UTC)
	to := time.Date(2026, 12, 4, 0, 3, 20, 0, time.UTC)
	for _, c := range []struct {
		bucket time.Time
		want   float64
	}{
		{time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), 30}, // 起点在桶中间
		{time.Date(2026, 12, 4, 0, 1, 0, 0, time.UTC), 60},
		{time.Date(2026, 12, 4, 0, 3, 0, 0, time.UTC), 20}, // 正在进行的桶
	} {
		if got := apm.BucketSeconds(c.bucket, 60, from, to); got != c.want {
			t.Errorf("桶 %v 覆盖 %v 秒，want %v", c.bucket.Format("15:04"), got, c.want)
		}
	}
}

// 各服务的曲线：一条查询按服务、命名空间、环境、时间桶分组，带时间条件与行数上限（dev / prod 共用 ClickHouse）
func TestServicesSeriesQuery(t *testing.T) {
	conds, _ := traceTimeCondition("Timestamp", 7*24*time.Hour, "", "")
	q := servicesSeriesQuery(21600, conds)
	for _, must := range []string{"INTERVAL 21600 SECOND", "Timestamp >= now() - INTERVAL 604800 SECOND", "GROUP BY ServiceName, ns, env, bucket", "deployment.environment.name", "'deployment.environment'", "LIMIT "} {
		if !strings.Contains(q, must) {
			t.Errorf("缺少 %q：\n%s", must, q)
		}
	}
}
