package ingress

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/slo"
)

var siteStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func siteMinute(n int) time.Time { return siteStart.Add(time.Duration(n) * time.Minute) }

var siteBounds = []float64{10, 50, 100}

// siteRows 两个后端、两个入口实例，第 0–9 分钟每分钟一份累积计数：前 5 分钟每分钟 60 个都在 10ms 以内，之后每分钟另有 60 个在 50–100ms、其中 6 个 5xx
func siteRows() *querytest.CannedRows {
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
			snapshotRow(siteMinute(m), "node-1", "checkout", siteBounds, []uint64{fast, 0, 0, 0}, 0),
			snapshotRow(siteMinute(m), "node-2", "cart", siteBounds, []uint64{0, 0, slow, 0}, 0))
	}
	return &querytest.CannedRows{ByText: map[string][][]any{countRows: counts, durationRows: buckets}}
}

// 两种查询各自才有的一段
const (
	countRows    = "HAVING requests > 0"
	durationRows = "ExplicitBounds AS bounds"
)

// snapshotRow 一条累积计数器在一格里：只有一份样本，最晚的、最早的、最多的是同一份
func snapshotRow(at time.Time, instance, service string, bounds []float64, counts []uint64, born uint8) []any {
	var total uint64
	for _, n := range counts {
		total += n
	}
	return []any{at, instance, "shop", service, "", "", bounds, counts, counts, counts, float64(total), float64(total), float64(total), total, total, total, born}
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
	if window := slo.IngressRecentWindow.Seconds(); first.RPS != sqlpart.RoundRPS(240/window) || first.ErrorRate != 0 || first.P95Ms == nil || *first.P95Ms > 10 {
		t.Errorf("第 4 分钟：%+v", first)
	}
	// 第 5–9 分钟：快的 300 个、慢的 300 个（5xx 30 个），第 95 个落在 50–100ms 那一桶
	if last.RPS != 2 || last.ErrorRate != 5 || last.P95Ms == nil || *last.P95Ms != slo.HistogramPercentile(siteBounds, []uint64{300, 0, 300, 0}, 0.95) {
		t.Errorf("第 9 分钟：%+v", last)
	}
	// 往前多读一段：第一个点之前的 5 分钟、与再前一份作底的累积计数
	for i, args := range client.Args {
		if from := args[0].(time.Time); from.After(siteMinute(4).Add(-slo.IngressRecentWindow)) || strings.Count(client.Queries[i], "?") != len(args) {
			t.Errorf("第 %d 条查询从 %v 查起", i, from)
		}
	}
}

// 计数器重启、实例换了、这一分钟没有样本：不出现负数，也不把旧的累积算进来
func TestSiteHistory_CounterResets(t *testing.T) {
	client := siteRows()
	bucket := func(m int, instance string, n uint64) []any {
		return snapshotRow(siteMinute(m), instance, "checkout", siteBounds, []uint64{n, 0, 0, 0}, 0)
	}
	client.ByText[countRows] = [][]any{{siteMinute(3), "shop", "checkout", "2", 30.0}}
	client.ByText[durationRows] = [][]any{
		bucket(1, "node-1", 5000), bucket(3, "node-1", 20), // 重启过：从 0 数起
		bucket(3, "node-9", 9000), // 刚见到的实例：第一份只作底
	}
	points, err := NewSiteHistoryRepository(client).SiteHistory(context.Background(), siteMinute(4), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || !points[0].Timestamp.Equal(siteMinute(3)) || points[0].P95Ms == nil || *points[0].P95Ms > 10 {
		t.Errorf("没有请求的分钟不出点，有的照出：%+v", points)
	}
}

// 几种入口同时在用，桶边界不一样：照样合成一条，落在两种各自的读数之间
func TestSiteHistory_DifferentBounds(t *testing.T) {
	client := siteRows()
	for i, row := range client.ByText[durationRows] {
		if row[3] == "cart" {
			client.ByText[durationRows][i][6] = []float64{5, 25, 125} // 第三格是 25–125
		}
	}
	points, err := NewSiteHistoryRepository(client).SiteHistory(context.Background(), siteMinute(9), 6)
	if err != nil {
		t.Fatal(err)
	}
	last := points[5]
	if points[0].P95Ms == nil || *points[0].P95Ms > 10 || last.RPS != 2 || last.P95Ms == nil || *last.P95Ms < 25 || *last.P95Ms > 125 {
		t.Errorf("得到 %+v … %+v", points[0], last)
	}
}

func TestSiteHistory_FailureIsNotEmpty(t *testing.T) {
	if _, err := NewSiteHistoryRepository(&querytest.CannedRows{Fail: errors.New("timeout")}).SiteHistory(context.Background(), siteStart, 60); err == nil {
		t.Error("查失败了却当成没有数据")
	}
}
