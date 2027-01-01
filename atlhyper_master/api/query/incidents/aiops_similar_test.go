package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 「以前出过类似的」写一般持续多久（中位数）与最长：一起很长的不把一般值拉高；只有 1 起不写中位数；2 起取两者之间
func TestDurationSpread(t *testing.T) {
	cases := []struct {
		name       string
		in         []int64
		wantMedian *int64
		wantMax    int64
	}{
		{"没有", nil, nil, 0},
		{"1 起", []int64{900}, nil, 900},
		{"2 起", []int64{600, 1200}, ptr64(900), 1200},
		{"有离群的长值", []int64{1500, 540, 19 * 3600, 1620, 600, 1200}, ptr64(1350), 19 * 3600},
		{"奇数", []int64{300, 100, 200}, ptr64(200), 300},
	}
	for _, c := range cases {
		median, longest := durationSpread(c.in)
		if (median == nil) != (c.wantMedian == nil) || (median != nil && *median != *c.wantMedian) || longest != c.wantMax {
			t.Errorf("%s：中位数 %v 最长 %d，应为 %v / %d", c.name, spreadValue(median), longest, spreadValue(c.wantMedian), c.wantMax)
		}
	}
}

func ptr64(v int64) *int64 { return &v }

func spreadValue(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// 失联关闭的那几起不知道何时结束：不进中位数与最长，另给几起被排除、几起算了时长（卡上写「不含失联关闭的 N 起」）
func TestSimilarOf_ExcludesLostClosed(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	resolved := start.Add(time.Hour)
	past := []*aiops.Incident{
		{ID: "inc-1", StartedAt: start.Add(3 * time.Hour), DurationS: 600, State: aiops.StateStable, ResolvedAt: &resolved, CloseReason: aiops.CloseReasonRecovered},
		{ID: "inc-2", StartedAt: start.Add(2 * time.Hour), DurationS: 30 * 3600, State: aiops.StateStable, ResolvedAt: &resolved, CloseReason: aiops.CloseReasonStale},
		{ID: "inc-3", StartedAt: start.Add(time.Hour), DurationS: 1200, State: aiops.StateRecovery},
	}
	out := similarOf(past, 7)
	if out.Count != 3 || out.LostCount != 1 || out.MeasuredCount != 2 {
		t.Fatalf("共 3 起、失联关闭 1 起、算时长 2 起：%+v", out)
	}
	if out.MedianDurationS == nil || *out.MedianDurationS != 900 || out.MaxDurationS != 1200 {
		t.Errorf("中位数 900、最长 1200（不含失联关闭那起的 30 小时）：%v / %d", spreadValue(out.MedianDurationS), out.MaxDurationS)
	}
	if len(out.Recent) != 3 || !out.Recent[1].EndUnknown || out.Recent[0].EndUnknown {
		t.Errorf("最近几起照列，失联关闭的那一行标不知道何时结束：%+v", out.Recent)
	}
}

// 对照：都是失联关闭的 → 没有能算的时长；没有失联关闭的 → 与原来一样
func TestSimilarOf_AllLostAndNone(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	resolved := start.Add(time.Hour)
	lost := &aiops.Incident{ID: "inc-l", StartedAt: start, DurationS: 7200, State: aiops.StateStable, ResolvedAt: &resolved, CloseReason: aiops.CloseReasonStale}
	out := similarOf([]*aiops.Incident{lost}, 7)
	if out.Count != 1 || out.LostCount != 1 || out.MeasuredCount != 0 || out.MedianDurationS != nil || out.MaxDurationS != 0 {
		t.Errorf("只有失联关闭的：不给时长：%+v", out)
	}
	ok := &aiops.Incident{ID: "inc-ok", StartedAt: start, DurationS: 900, State: aiops.StateRecovery}
	out = similarOf([]*aiops.Incident{ok}, 7)
	if out.Count != 1 || out.LostCount != 0 || out.MeasuredCount != 1 || out.MaxDurationS != 900 || out.MedianDurationS != nil {
		t.Errorf("没有失联关闭的：与原来一样：%+v", out)
	}
	if out = similarOf(nil, 7); out.Count != 0 || out.Recent == nil || out.WindowDays != 7 {
		t.Errorf("没有以前的：%+v", out)
	}
}
