package ingress

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/slo"
)

// histogramRow 一格里最晚的与最早的；没有重新数起过，最多的就是最晚的
func histogramRow(at time.Time, instance, route string, bounds []float64, latest, earliest []uint64, sums [2]float64, born uint8) []any {
	total := func(counts []uint64) (n uint64) {
		for _, c := range counts {
			n += c
		}
		return n
	}
	return []any{at, instance, "shop", "checkout", "", route, bounds, latest, earliest, latest, sums[0], sums[1], sums[0], total(latest), total(earliest), total(latest), born}
}

func increments(t *testing.T, rows ...[]any) []durationIncrement {
	t.Helper()
	var out []durationIncrement
	client := &querytest.CannedRows{ByText: map[string][][]any{durationRows: rows}}
	if err := readIngressHistograms(context.Background(), client, buildIngressLatencyQuery("", 60), nil, func(d durationIncrement) error {
		out = append(out, d)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// 每条计数器各减各的：实例、路由不一样的不混着做差；跨格的那一段算在后一格
func TestReadIngressHistograms_PerSeries(t *testing.T) {
	bounds := []float64{10, 50}
	got := increments(t,
		histogramRow(siteMinute(0), "a", "web", bounds, []uint64{105, 20, 0}, []uint64{100, 20, 0}, [2]float64{900, 800}, 0),
		histogramRow(siteMinute(0), "b", "web", bounds, []uint64{7, 0, 0}, []uint64{7, 0, 0}, [2]float64{30, 30}, 0), // 没有新来的
		histogramRow(siteMinute(0), "a", "api", bounds, []uint64{9000, 0, 0}, []uint64{8999, 0, 0}, [2]float64{5000, 4990}, 0),
		histogramRow(siteMinute(1), "a", "web", bounds, []uint64{105, 26, 1}, []uint64{105, 24, 0}, [2]float64{1300, 1200}, 0),
	)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if !slices.Equal(got[0].counts, []uint64{5, 0, 0}) || got[0].sum != 100 || got[0].count != 5 {
		t.Errorf("第一格用格里最早的那一份作底：%+v", got[0])
	}
	if !slices.Equal(got[1].counts, []uint64{1, 0, 0}) || got[1].sum != 10 {
		t.Errorf("另一条路由各数各的：%+v", got[1])
	}
	if !slices.Equal(got[2].counts, []uint64{0, 6, 1}) || got[2].sum != 400 || got[2].count != 7 || !got[2].at.Equal(siteMinute(1)) {
		t.Errorf("第二格的底是上一格最晚的那一份：%+v", got[2])
	}
}

// 从零数起的：第一份整个都是新来的。计数器重启：取重启之后的数
func TestReadIngressHistograms_BornAndReset(t *testing.T) {
	bounds := []float64{10, 50}
	got := increments(t,
		histogramRow(siteMinute(0), "a", "web", bounds, []uint64{40, 0, 0}, []uint64{38, 0, 0}, [2]float64{200, 190}, 1),
		histogramRow(siteMinute(1), "a", "web", bounds, []uint64{3, 0, 0}, []uint64{1, 0, 0}, [2]float64{12, 4}, 1),
	)
	if len(got) != 2 || got[0].count != 40 || got[0].sum != 200 || got[1].count != 3 || got[1].sum != 12 {
		t.Fatalf("%+v", got)
	}
	// 一格里重启：重启之前又来了 5 个，之后来了 3 个
	restarted := histogramRow(siteMinute(1), "a", "web", bounds, []uint64{1, 2, 0}, []uint64{41, 0, 0}, [2]float64{70, 210}, 0)
	restarted[9], restarted[12], restarted[15] = []uint64{44, 1, 0}, 260.0, uint64(45)
	got = increments(t, histogramRow(siteMinute(0), "a", "web", bounds, []uint64{40, 0, 0}, []uint64{40, 0, 0}, [2]float64{200, 200}, 0), restarted)
	if len(got) != 1 || !slices.Equal(got[0].counts, []uint64{5, 3, 0}) || got[0].sum != 130 || got[0].count != 8 {
		t.Fatalf("%+v", got)
	}
}

// 桶调细了：前后两种边界各减各的
func TestReadIngressHistograms_BoundsChanged(t *testing.T) {
	got := increments(t,
		histogramRow(siteMinute(0), "a", "web", []float64{100, 300}, []uint64{12, 0, 0}, []uint64{10, 0, 0}, [2]float64{60, 50}, 0),
		histogramRow(siteMinute(1), "a", "web", []float64{50, 100}, []uint64{4, 0, 0}, []uint64{1, 0, 0}, [2]float64{20, 5}, 0),
	)
	if len(got) != 2 || got[0].count != 2 || got[1].count != 3 {
		t.Fatalf("%+v", got)
	}
}

type fixedNames map[string]string

func (n fixedNames) ServiceOf(backend string) (string, bool) { key, ok := n[backend]; return key, ok }
func (n fixedNames) BackendNames(context.Context) (repository.BackendNames, error) {
	return n, nil
}

type unreadableNames struct{}

func (unreadableNames) BackendNames(context.Context) (repository.BackendNames, error) {
	return nil, context.DeadlineExceeded
}

// 入口写成一个拼起来的名字的：对得回服务的并到那个服务上，对不回的留着原样的名字；读不到集群里的服务与路由时这一次不给
func TestListIngressSLO_BackendNames(t *testing.T) {
	counts := [][]any{
		{"", "shop-checkout-8080@kubernetes", "2", 80.0}, {"", "shop-web-0123456789abcdef0123@kubernetescrd", "5", 20.0},
		{"", "legacy@file", "2", 5.0}, {"shop", "cart", "2", 3.0},
	}
	durations := []any{siteMinute(0), "a", "", "shop-checkout-8080@kubernetes", "", "", []float64{100, 300, 1200, 5000}, []uint64{80, 0, 0, 0, 0}, []uint64{0, 0, 0, 0, 0}, []uint64{80, 0, 0, 0, 0},
		800.0, 0.0, 800.0, uint64(80), uint64(0), uint64(80), uint8(0)}
	client := &querytest.CannedRows{ByText: map[string][][]any{"SELECT ns, svc, class, sum(increment)": counts, durationRows: {durations}}}
	names := fixedNames{"shop-checkout-8080@kubernetes": "shop/checkout", "shop-web-0123456789abcdef0123@kubernetescrd": "shop/checkout"}
	items, _, err := (&sloRepository{client: client, backends: names}).queryIngressSLO(context.Background(), "", 300)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int64{}
	for _, it := range items {
		got[it.ServiceKey] = [2]int64{it.TotalRequests, it.TotalErrors}
		if want := it.ServiceKey == "shop/checkout"; it.LatencyCoarse != want || (it.AvgMs > 0) != want {
			t.Errorf("%s：分得很粗 = %v，平均 %v", it.ServiceKey, it.LatencyCoarse, it.AvgMs)
		}
	}
	if len(got) != 3 || got["shop/checkout"] != [2]int64{100, 20} || got["legacy@file"] != [2]int64{5, 0} || got["shop/cart"] != [2]int64{3, 0} {
		t.Errorf("%v", got)
	}
	if _, _, err := (&sloRepository{client: client, backends: unreadableNames{}}).queryIngressSLO(context.Background(), "", 300); err == nil {
		t.Error("读不到集群里的服务与路由时要报错：换一个名字交出去，历史会断成两截")
	}
}

func TestHistogramPercentile_P50(t *testing.T) {
	// Buckets: [0, 10), [10, 50), [50, 100), [100, +Inf)
	bounds := []float64{10, 50, 100}
	counts := []uint64{20, 30, 40, 10} // total=100

	p50 := slo.HistogramPercentile(bounds, counts, 0.50)

	// P50: target = 50
	// bucket 0: cumulative=20 < 50
	// bucket 1: cumulative=50 >= 50
	// lower=10, upper=50, prevCumulative=20, c=30
	// fraction = (50-20)/30 = 1.0
	// result = 10 + 1.0 * (50-10) = 50
	if p50 != 50 {
		t.Errorf("expected P50=50, got %f", p50)
	}
}

func TestHistogramPercentile_P99(t *testing.T) {
	bounds := []float64{10, 50, 100}
	counts := []uint64{20, 30, 40, 10} // total=100

	p99 := slo.HistogramPercentile(bounds, counts, 0.99)

	// target = 99
	// bucket 0: 20 < 99
	// bucket 1: 50 < 99
	// bucket 2: 90 < 99
	// bucket 3 (Inf): 100 >= 99 -> return bounds[last]=100
	if p99 != 100 {
		t.Errorf("expected P99=100, got %f", p99)
	}
}

func TestHistogramPercentile_Empty(t *testing.T) {
	v := slo.HistogramPercentile(nil, nil, 0.5)
	if v != 0 {
		t.Errorf("expected 0 for empty, got %f", v)
	}

	v = slo.HistogramPercentile([]float64{10}, []uint64{0, 0}, 0.5)
	if v != 0 {
		t.Errorf("expected 0 for zero total, got %f", v)
	}
}

func TestHistogramPercentile_Boundary(t *testing.T) {
	bounds := []float64{10, 50}
	counts := []uint64{10, 0, 0}

	// All in first bucket, p=0
	v := slo.HistogramPercentile(bounds, counts, 0)
	if v != 0 {
		t.Errorf("expected 0 for p=0, got %f", v)
	}

	// p=1
	v = slo.HistogramPercentile(bounds, counts, 1)
	if v != 50 {
		t.Errorf("expected 50 for p=1, got %f", v)
	}
}
