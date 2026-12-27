package query

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/slo"
)

var siteStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func siteMinute(n int) time.Time { return siteStart.Add(time.Duration(n) * time.Minute) }

var siteBounds = []float64{10, 50, 100}

// siteRows 两个后端、两个入口实例，第 0–9 分钟每分钟一份累积计数：前 5 分钟每分钟 60 个都在 10ms 以内，之后每分钟另有 60 个在 50–100ms、其中 6 个 5xx
func siteRows() *cannedRows {
	var counts, buckets [][]any
	fast, slow := uint64(1000), uint64(0) // 计数器从很久以前累积到现在：不能把旧的算进来
	for m := range 10 {
		if m > 0 {
			fast += 60
			counts = append(counts, []any{siteMinute(m), "shop", "checkout", "2", 60.0})
		}
		if m >= 5 {
			slow += 60
			counts = append(counts, []any{siteMinute(m), "shop", "cart", "2", 54.0}, []any{siteMinute(m), "shop", "cart", "5", 6.0})
		}
		buckets = append(buckets,
			[]any{siteMinute(m), "envoy-1", "shop", "checkout", siteBounds, []uint64{fast, 0, 0, 0}},
			[]any{siteMinute(m), "envoy-2", "shop", "cart", siteBounds, []uint64{0, 0, slow, 0}})
	}
	return &cannedRows{byText: map[string][][]any{metricIngressRequestTotal: counts, metricIngressDurationBucket: buckets}}
}

// 每分钟一个点，看的是它之前 5 分钟：与快照里「现在」的读数同一段、同一个算法
func TestSiteHistory_RollingWindow(t *testing.T) {
	client := siteRows()
	points, err := NewSiteHistoryRepository(client).SiteHistory(context.Background(), siteMinute(9).Add(30*time.Second), 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 6 || !points[0].Timestamp.Equal(siteMinute(4)) || !points[5].Timestamp.Equal(siteMinute(9)) {
		t.Fatalf("要第 4–9 分钟，得到 %+v", points)
	}
	first, last := points[0], points[5]
	if window := slo.IngressRecentWindow.Seconds(); first.RPS != roundRPS(240/window) || first.ErrorRate != 0 || first.P95Ms == nil || *first.P95Ms > 10 {
		t.Errorf("第 4 分钟：%+v", first)
	}
	// 第 5–9 分钟：快的 300 个、慢的 300 个（5xx 30 个），第 95 个落在 50–100ms 那一桶
	if last.RPS != 2 || last.ErrorRate != 5 || last.P95Ms == nil || *last.P95Ms != slo.HistogramPercentile(siteBounds, []uint64{300, 0, 300, 0}, 0.95) {
		t.Errorf("第 9 分钟：%+v", last)
	}
	// 往前多读一段：第一个点之前的 5 分钟、与再前一份作底的累积计数
	for i, args := range client.args {
		if from := args[0].(time.Time); from.After(siteMinute(4).Add(-slo.IngressRecentWindow)) || strings.Count(client.queries[i], "?") != len(args) {
			t.Errorf("第 %d 条查询从 %v 查起", i, from)
		}
	}
}

// 计数器重启、实例换了、这一分钟没有样本：不出现负数，也不把旧的累积算进来
func TestSiteHistory_CounterResets(t *testing.T) {
	client := siteRows()
	bucket := func(m int, instance string, n uint64) []any {
		return []any{siteMinute(m), instance, "shop", "checkout", siteBounds, []uint64{n, 0, 0, 0}}
	}
	client.byText[metricIngressRequestTotal] = [][]any{{siteMinute(3), "shop", "checkout", "2", 30.0}}
	client.byText[metricIngressDurationBucket] = [][]any{
		bucket(1, "envoy-1", 5000), bucket(3, "envoy-1", 20), // 重启过：从 0 数起
		bucket(3, "envoy-9", 9000), // 刚见到的实例：第一份只作底
	}
	points, err := NewSiteHistoryRepository(client).SiteHistory(context.Background(), siteMinute(4), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || !points[0].Timestamp.Equal(siteMinute(3)) || points[0].P95Ms == nil || *points[0].P95Ms > 10 {
		t.Errorf("没有请求的分钟不出点，有的照出：%+v", points)
	}
}

// 各入口的桶边界不一样：不能相加，这几个点不给 P95（请求量照给）
func TestSiteHistory_DifferentBounds(t *testing.T) {
	client := siteRows()
	for i, row := range client.byText[metricIngressDurationBucket] {
		if row[3] == "cart" {
			client.byText[metricIngressDurationBucket][i][4] = []float64{5, 25, 125}
		}
	}
	points, err := NewSiteHistoryRepository(client).SiteHistory(context.Background(), siteMinute(9), 6)
	if err != nil {
		t.Fatal(err)
	}
	if points[0].P95Ms == nil || points[5].P95Ms != nil || points[5].RPS != 2 {
		t.Errorf("得到 %+v … %+v", points[0], points[5])
	}
}

func TestSiteHistory_FailureIsNotEmpty(t *testing.T) {
	if _, err := NewSiteHistoryRepository(&cannedRows{fail: errors.New("timeout")}).SiteHistory(context.Background(), siteStart, 60); err == nil {
		t.Error("查失败了却当成没有数据")
	}
}

// 累积计数按入口实例分开取，⛔ 不混着做差；不出现具体入口程序的名字
func TestSiteBucketQuery(t *testing.T) {
	sql := buildSiteBucketQuery()
	for _, want := range []string{"GROUP BY ts, inst, ns, svc", labelInstance, "TimeUnix >= ? AND TimeUnix < ?"} {
		if !strings.Contains(sql, want) {
			t.Errorf("缺 %s：%s", want, sql)
		}
	}
}
