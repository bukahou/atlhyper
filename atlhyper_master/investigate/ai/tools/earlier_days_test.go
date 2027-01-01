package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// daysHours 每个整点小时里 shop/gateway 有 60 个请求；几天前的 P95 照 p95（第 0 个是昨天），0 = 没存着
type daysHours struct {
	now time.Time
	p95 []float64
}

func (d daysHours) stats(hour time.Time) (apm.RequestStats, bool) {
	day := int(d.now.Truncate(time.Hour).Sub(hour).Hours()+12) / 24
	if day < 1 || day > len(d.p95) || d.p95[day-1] == 0 {
		return apm.RequestStats{}, false
	}
	ns := uint64(d.p95[day-1] * 1e6)
	encoded, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(ns)}, []uint64{60})
	if err != nil {
		panic(err)
	}
	return apm.RequestStats{Count: 60, Errors: 3, SumNs: 60 * ns, MinNs: ns, MaxNs: ns, Latency: encoded}, true
}

func (d daysHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	s, ok := d.stats(hour)
	if !ok {
		return nil, nil
	}
	return &cluster.ServicesHour{Services: []apm.HourService{{Name: "gateway", Namespace: "shop", RequestStats: s}, {Name: "gateway", Namespace: "other", RequestStats: apm.RequestStats{Count: 9000}}}}, nil
}

func (d daysHours) OperationsHour(_ context.Context, _ string, hour time.Time) ([]apm.HourOperation, bool, error) {
	s, ok := d.stats(hour)
	return []apm.HourOperation{{Service: "gateway", Namespace: "shop", Operation: "GET /items", RequestStats: s}, {Service: "gateway", Namespace: "shop", Operation: "POST /login", RequestStats: s}}, ok, nil
}

// 「从什么时候变慢的」：服务详情直接带着前几天同一时刻的数，并写明从哪天起就这样，不用模型自己想到去比
func TestQueryService_EarlierDays(t *testing.T) {
	now := time.Now().UTC()
	day := func(n int) string {
		return now.Add(-15 * time.Minute).Truncate(time.Hour).Add(-time.Duration(24*n) * time.Hour).Format(time.RFC3339)
	}
	for _, c := range []struct {
		name string
		p95  []float64 // 昨天、前天……；现在是 57 毫秒
		days int
		read []string
	}{
		{"一直就这样", []float64{55, 60, 52, 58, 50, 61, 54}, 7, []string{"不是今天才变慢的", "看不出是哪天开始的"}},
		{"三天前开始的", []float64{55, 60, 52, 12, 11, 12, 13}, 7, []string{"从 " + day(3) + " 起", "再早的 " + day(4) + " 还是 12 毫秒", "不是今天才变慢的"}},
		{"今天才慢", []float64{12, 11, 12}, 3, []string{day(1) + " 同一时刻 P95 是 12 毫秒", "那之后变慢的"}},
		{"比前几天都慢一些", []float64{42, 41}, 2, []string{"比它们都慢一些"}},
		{"中间几天没有存着", []float64{0, 0, 56, 0, 12}, 2, []string{"从 " + day(3) + " 起"}},
		{"一天都没有存着", nil, 0, nil},
	} {
		f := newQuestionFixture()
		f.hours = daysHours{now: now.Add(-15 * time.Minute), p95: c.p95}
		got := askTool(t, f, "query_service", `{"namespace":"shop","name":"gateway"}`, allowAll)
		days, _ := pathOf(got, "earlierDays").([]any)
		read, _ := pathOf(got, "earlierDaysRead").(string)
		if len(days) != c.days {
			t.Errorf("%s：%d 天，要 %d 天", c.name, len(days), c.days)
		}
		for _, want := range c.read {
			if !strings.Contains(read, want) {
				t.Errorf("%s：没写「%s」：%s", c.name, want, read)
			}
		}
		if c.days > 0 && (pathOf(got, "earlierDays", 0, "errorPct") != float64(5) || pathOf(got, "earlierDays", 0, "requests").(float64) < 60) {
			t.Errorf("%s：第一天 %v", c.name, days[0])
		}
	}
	// 看好几天合起来的没有「同一时刻」可比；没接上按小时的统计时照旧
	f := newQuestionFixture()
	for _, params := range []string{`{"namespace":"shop","name":"gateway"}`} {
		if got := askTool(t, f, "query_service", params, allowAll); pathOf(got, "earlierDays") != nil {
			t.Errorf("没接上时不该有：%v", pathOf(got, "earlierDays"))
		}
	}
}

func TestEarlierDays_WindowAndOperation(t *testing.T) {
	now := time.Now().UTC()
	hours := daysHours{now: now.Add(-15 * time.Minute), p95: []float64{40, 40}}
	d := Deps{ServiceHours: hours}
	out := map[string]any{}
	w, _, _, err := serviceWindowOf(queryServiceParams{TimeRange: "24h"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := addEarlierDays(t.Context(), out, w, now, 50, d.serviceHours("c1", "shop", "gateway", "")); err != nil || len(out) != 0 {
		t.Errorf("一整天的不比：%v %v", out, err)
	}
	if err := addEarlierDays(t.Context(), out, nil, now, 41, d.operationHours("c1", "shop", "gateway", "", "POST /login")); err != nil {
		t.Fatal(err)
	}
	if days := out["earlierDays"].([]earlierDay); len(days) != 2 || days[0].P95Ms < 38 || days[0].P95Ms > 42 {
		t.Errorf("一个接口的：%+v", days)
	}
	var _ aiops.OperationHourReader = hours
}
