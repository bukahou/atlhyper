package slo

import (
	"math"
	"slices"
	"testing"
)

func merged(parts ...histogramPart) ([]float64, []uint64) {
	var h Histogram
	for _, p := range parts {
		h.Add(p.bounds, p.counts)
	}
	return h.Merged()
}

func TestHistogram_SameBoundsAddUp(t *testing.T) {
	bounds, counts := merged(histogramPart{[]float64{10, 50}, []uint64{1, 2, 3}}, histogramPart{[]float64{10, 50}, []uint64{4, 0, 1}})
	if !slices.Equal(bounds, []float64{10, 50}) || !slices.Equal(counts, []uint64{5, 2, 4}) {
		t.Errorf("%v %v", bounds, counts)
	}
}

// 边界不一样：取并集，一桶按宽度分到各格；合计一个不多一个不少
func TestHistogram_DifferentBounds(t *testing.T) {
	coarse := histogramPart{[]float64{100, 300}, []uint64{90, 10, 2}}
	fine := histogramPart{[]float64{50, 100, 200, 1000}, []uint64{5, 0, 0, 4, 1}}
	bounds, counts := merged(coarse, fine)
	if !slices.Equal(bounds, []float64{50, 100, 200, 300, 1000}) {
		t.Fatalf("边界：%v", bounds)
	}
	// 0–100 的 90 个对半分；100–300 的 10 个对半分；超出 300 的 2 个算在 300–1000；fine 的 200–1000 的 4 个按 1:7 分
	if want := []uint64{50, 45, 5, 6, 5, 1}; !slices.Equal(counts, want) {
		t.Errorf("各格：%v，要 %v", counts, want)
	}
	var total uint64
	for _, n := range counts {
		total += n
	}
	if total != 112 {
		t.Errorf("合计 %d，要 112", total)
	}
	// 合起来的分位在两份各自的分位之间
	p := HistogramPercentile(bounds, counts, 0.5)
	if a := HistogramPercentile(coarse.bounds, coarse.counts, 0.5); math.Abs(p-a) > 10 {
		t.Errorf("粗的那份占大头，合起来的中位数 %v 该离它的 %v 不远", p, a)
	}
}

// 没有请求的那一份不参加：不因为它把边界撑开
func TestHistogram_EmptyPartIgnored(t *testing.T) {
	bounds, counts := merged(histogramPart{[]float64{100, 300}, []uint64{0, 0, 0}}, histogramPart{[]float64{50}, []uint64{3, 1}})
	if !slices.Equal(bounds, []float64{50}) || !slices.Equal(counts, []uint64{3, 1}) {
		t.Errorf("%v %v", bounds, counts)
	}
	if bounds, counts = merged(histogramPart{[]float64{100}, []uint64{0, 0}}); len(bounds) != 1 || len(counts) != 2 {
		t.Errorf("都没有请求时照给边界：%v %v", bounds, counts)
	}
	var none Histogram
	if bounds, counts = none.Merged(); bounds != nil || counts != nil {
		t.Errorf("什么都没加：%v %v", bounds, counts)
	}
}

func TestHistogram_Coarse(t *testing.T) {
	four, eleven := []float64{100, 300, 1200, 5000}, []float64{5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000}
	var h Histogram
	h.Add(eleven, append(make([]uint64, 11), 3))
	h.Add(four, make([]uint64, 5))
	if h.Coarse() {
		t.Error("粗的那一份没有请求，不算")
	}
	h.Add(four, []uint64{1})
	if !h.Coarse() {
		t.Error("掺进了四档的，P95 就只是估的")
	}
}

// 落在哪一格的下边：正好到这一格为止的也算在这一格
func TestPercentileFloor(t *testing.T) {
	bounds := []float64{100, 300, 1200, 5000}
	for name, tc := range map[string]struct {
		counts []uint64
		want   float64
	}{
		"都很快":     {[]uint64{100, 0, 0, 0, 0}, 0},
		"正好 95 个": {[]uint64{95, 5, 0, 0, 0}, 0},
		"第二格":     {[]uint64{94, 6, 0, 0, 0}, 100},
		"第三格":     {[]uint64{10, 10, 80, 0, 0}, 300},
		"超出最后一档":  {[]uint64{0, 0, 0, 0, 7}, 5000},
		"没有请求":    {[]uint64{0, 0, 0, 0, 0}, 0},
	} {
		if got := PercentileFloor(bounds, tc.counts, 0.95); got != tc.want {
			t.Errorf("%s：%v，要 %v", name, got, tc.want)
		}
	}
}
