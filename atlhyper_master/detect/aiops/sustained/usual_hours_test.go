package sustained

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// dayHours 一个服务每个小时的中位耗时由 median 给；两个接口：一个平时就慢，用得少
type dayHours struct {
	median func(hour time.Time) float64
	since  time.Time // 更早的没存着
}

func (d dayHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	if hour.Before(d.since) {
		return nil, nil
	}
	return &cluster.ServicesHour{Services: []apm.HourService{{Hour: hour.Unix(), Name: "cart", Namespace: "shop", RequestStats: latencyAround(d.median(hour), 0.2, 3000)}}}, nil
}

func (d dayHours) OperationsHour(_ context.Context, _ string, hour time.Time) ([]apm.HourOperation, bool, error) {
	if hour.Before(d.since) {
		return nil, false, nil
	}
	row := func(name string, median float64, n int) apm.HourOperation {
		return apm.HourOperation{Hour: hour.Unix(), Service: "cart", Namespace: "shop", Operation: name, RequestStats: latencyAround(median, 0.2, n)}
	}
	return []apm.HourOperation{row("GET /cart", 40, 3000), row("GET /report", 800, 1)}, true, nil
}

const cartKey = "shop/service/cart"

func TestUsualHours_SameTime(t *testing.T) {
	at := time.Date(2026, 3, 10, 10, 20, 0, 0, time.UTC)
	batch := func(hour time.Time) float64 { // 每天十点那个小时慢四倍
		if hour.Hour() == 10 {
			return 160
		}
		return 40
	}
	once := func(hour time.Time) float64 { // 只有前天十点慢过
		if hour.Hour() == 10 && hour.Day() == 8 {
			return 160
		}
		return 40
	}
	for _, c := range []struct {
		name  string
		hours dayHours
		ok    bool
		least float64 // 比平常多慢的至少几分钟
		most  float64
	}{
		{"每天这个时候都慢", dayHours{median: batch}, true, 55, 61},
		{"只有一天慢过", dayHours{median: once}, true, 0, 0.5},
		{"只存着两天", dayHours{median: batch, since: at.Add(-50 * time.Hour)}, false, 0, 61},
	} {
		got, ok := NewUsualHours("c1", c.hours).SameTimeOf(cartKey, at, at.Add(25*time.Minute), at, at.Add(30*time.Minute), false, 100)
		if ok != c.ok || got.MoreMinutes < c.least || got.MoreMinutes > c.most {
			t.Errorf("%s：%+v %v", c.name, got, ok)
		}
	}
	if NewUsualHours("c1", nil) != nil {
		t.Error("没接上时该是 nil")
	}
	var none *UsualHours
	if _, ok := none.SameTimeOf(cartKey, at, at.Add(time.Hour), at, at, false, 100); ok || none.OnlyMix(cartKey, 10, nil, at, at, MixLine{Ms: 100, Share: 0.01}) {
		t.Error("没接上时什么都不知道")
	}
}

func TestUsualHours_OnlyMix(t *testing.T) {
	at := time.Date(2026, 3, 10, 10, 20, 0, 0, time.UTC)
	u := NewUsualHours("c1", dayHours{median: func(time.Time) float64 { return 40 }})
	op := func(name string, n int64, ms float64) *apm.OperationStats {
		return &apm.OperationStats{OperationName: name, SpanCount: n, P50Ms: ms, P95Ms: ms * 1.3, P99Ms: ms * 1.6}
	}
	for _, c := range []struct {
		name string
		n    int64
		ops  []*apm.OperationStats
		want bool
	}{
		{"慢的接口用得多了，它自己没变", 1000, []*apm.OperationStats{op("GET /cart", 900, 40), op("GET /report", 100, 800)}, true},
		{"慢的接口用得多了，它自己又慢了一倍", 1000, []*apm.OperationStats{op("GET /cart", 900, 40), op("GET /report", 100, 1600)}, false},
		{"常用的接口慢了", 1000, []*apm.OperationStats{op("GET /cart", 900, 400), op("GET /report", 100, 800)}, false},
		{"没见过的慢接口", 1000, []*apm.OperationStats{op("GET /cart", 900, 40), op("GET /export", 100, 800)}, false},
		{"接口的数不全", 1000, []*apm.OperationStats{op("GET /cart", 500, 40), op("GET /report", 100, 800)}, false},
	} {
		if got := u.OnlyMix(cartKey, c.n, c.ops, at, at.Add(20*time.Minute), MixLine{Ms: 200, Share: 0.01, Requests: 2 * float64(c.n), Least: 5}); got != c.want {
			t.Errorf("%s：得 %v", c.name, got)
		}
	}
}
