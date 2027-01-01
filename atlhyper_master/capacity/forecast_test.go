package capacity

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

var today = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// series 从 today 往前 n 天，每天 start + step·i（加一点交替的抖动，让残差不为 0）
func series(n int, start, step, jitter float64) []model.CapacityPoint {
	out := make([]model.CapacityPoint, n)
	for i := 0; i < n; i++ {
		j := jitter
		if i%2 == 1 {
			j = -jitter
		}
		out[i] = model.CapacityPoint{Day: today.AddDate(0, 0, i-n+1).Format(dayLayout), Value: start + step*float64(i) + j}
	}
	return out
}

func TestMergeHistory(t *testing.T) {
	old := []model.CapacityPoint{{Day: "2026-10-15", Value: 10}, {Day: "2026-11-29", Value: 50}, {Day: "2026-11-30", Value: 60}}
	fresh := []model.CapacityPoint{{Day: "2026-11-30", Value: 55}, {Day: "2026-12-01", Value: 61}}
	got := mergeHistory(old, fresh, today, 30)
	want := []model.CapacityPoint{{Day: "2026-11-29", Value: 50}, {Day: "2026-11-30", Value: 60}, {Day: "2026-12-01", Value: 61}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("同一天取较大的、只留 30 天、按日期排：%v", got)
	}
}

func TestForecastOf(t *testing.T) {
	p := model.DefaultCapacityParams()
	item := model.CapacityForecast{Key: "volume:data:db", Kind: model.CapacityKindVolume}

	// 每天涨 1.27 个百分点，今天 78%：约 17 天后满
	d := forecastOf(item, series(30, 41.2, 1.27, 0.4), today, p, nil)
	if d.Item.Eta.State != model.CapacityEtaDays || *d.Item.Eta.Days < 16 || *d.Item.Eta.Days > 19 {
		t.Fatalf("多久用完：%+v", d.Item.Eta)
	}
	if d.Item.Eta.Earliest == "" || d.Item.Eta.Latest == "" || d.Item.Eta.Earliest > d.FullAt || d.Item.Eta.Latest < d.FullAt {
		t.Errorf("范围要包住中间估计：%+v %s", d.Item.Eta, d.FullAt)
	}
	if d.Item.Tone != "crit" && d.Item.Tone != "warn" {
		t.Errorf("一个月内会满要提醒：%q", d.Item.Tone)
	}
	if *d.Item.WeeklyGrowthPct < 8.5 || *d.Item.WeeklyGrowthPct > 9.3 || d.Item.Days != 30 {
		t.Errorf("每周涨：%v 天数 %d", *d.Item.WeeklyGrowthPct, d.Item.Days)
	}
	if len(d.Projection) != p.HorizonDays || d.Projection[len(d.Projection)-1].Value != 100 {
		t.Errorf("往后推 30 天，满了封顶 100：%+v", d.Projection[len(d.Projection)-1])
	}
	for _, pt := range d.Projection {
		if pt.Low > pt.Value || pt.High < pt.Value {
			t.Fatalf("范围要包住中间值：%+v", pt)
		}
	}

	if d := forecastOf(item, series(6, 40, 2, 0.2), today, p, nil); d.Item.Eta.State != model.CapacityEtaInsufficient || d.Item.WeeklyGrowthPct != nil || len(d.Projection) != 0 {
		t.Errorf("不到 7 天不预测：%+v", d.Item)
	}
	if d := forecastOf(item, series(10, 60, -0.5, 0.2), today, p, nil); d.Item.Eta.State != model.CapacityEtaNever || d.Item.Tone != "" {
		t.Errorf("在降：不会满：%+v", d.Item)
	}
	if d := forecastOf(item, series(10, 100, 0, 0), today, p, nil); d.Item.Eta.State != model.CapacityEtaAlready || d.Item.Tone != "crit" {
		t.Errorf("已经满了：%+v", d.Item)
	}
	if d := forecastOf(item, series(10, 90, 0.01, 0.1), today, p, nil); d.Item.Tone != "warn" {
		t.Errorf("用到告警线以上就算慢也要提醒：%+v", d.Item)
	}
	if d := forecastOf(item, nil, today, p, nil); d.Item.Eta.State != model.CapacityEtaInsufficient || d.Item.NowPct != 0 {
		t.Errorf("没有数据：%+v", d.Item)
	}
}

func TestSortForecasts(t *testing.T) {
	days := func(v float64) *float64 { return &v }
	items := []model.CapacityForecast{
		{Key: "c", Eta: model.CapacityEta{State: model.CapacityEtaInsufficient}},
		{Key: "b", Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: days(40)}},
		{Key: "d", Eta: model.CapacityEta{State: model.CapacityEtaNever}, NowPct: 70},
		{Key: "a", Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: days(17)}},
		{Key: "e", Eta: model.CapacityEta{State: model.CapacityEtaAlready}},
	}
	sortForecasts(items)
	got := ""
	for _, it := range items {
		got += it.Key
	}
	if got != "eabdc" {
		t.Errorf("已满 → 天数少 → 不会满 → 数据不够：%s", got)
	}
}

// 用量不变、中间缺一天：浮点误差会算出极小的正斜率，不能算成「几亿天后用完」并排到最前面
func TestForecastOf_FlatWithGapIsNever(t *testing.T) {
	p := model.DefaultCapacityParams()
	item := model.CapacityForecast{Key: "volume:data:db", Kind: model.CapacityKindVolume}
	for gap := 1; gap < 9; gap++ {
		var h []model.CapacityPoint
		for i := 0; i < 10; i++ {
			if i == gap {
				continue
			}
			h = append(h, model.CapacityPoint{Day: today.AddDate(0, 0, i-9).Format(dayLayout), Value: 37.3})
		}
		d := forecastOf(item, h, today, p, nil)
		if d.Item.Eta.State != model.CapacityEtaNever || d.Item.Eta.Days != nil || len(d.Projection) != 0 {
			t.Errorf("缺第 %d 天：%+v", gap, d.Item.Eta)
		}
	}
	// 涨得极慢（十年以上才满）：也算不会满，不给日期
	if d := forecastOf(item, series(10, 20, 0.001, 0), today, p, nil); d.Item.Eta.State != model.CapacityEtaNever {
		t.Errorf("十年以上才满：%+v", d.Item.Eta)
	}
}
