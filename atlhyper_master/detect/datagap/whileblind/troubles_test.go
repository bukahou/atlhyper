package whileblind

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 断了四十分钟：每分钟的失败率、P95 照给的写，之前与之后也是。平时失败 0.2%、P95 40 毫秒
var (
	t0   = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	back = t0.Add(40 * time.Minute)
)

type minutes func(m int) (n, failing, p95 float64)

// station 查得到的：各服务每分钟的请求；later 不为零时只查得到这一刻之前的（还在补）
type station struct {
	services map[string]minutes
	until    time.Time
	asked    int
	fails    bool
}

func (s *station) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	if s.asked++; s.fails {
		return errors.New("超时")
	}
	p := q.(command.QueryTracesParams)
	from, _ := time.Parse(time.RFC3339, p.StartTime)
	to, _ := time.Parse(time.RFC3339, p.EndTime)
	step := time.Duration(apm.ListSeriesStep(int64(to.Sub(from).Seconds()))) * time.Second
	if p.SubAction == command.TraceListServices {
		step = to.Sub(from)
	}
	rows, series := []apm.APMService{}, apm.ServicesTimeSeries{StepSeconds: int64(step.Seconds())}
	for name, f := range s.services {
		one := apm.ServiceTimeSeries{Service: name, Namespace: "shop", Environment: "prod", StepSeconds: series.StepSeconds}
		for at := from; at.Before(to); at = at.Add(step) {
			n, bad, slowest := 0.0, 0.0, 0.0
			for m := at; m.Before(at.Add(step)) && m.Before(to); m = m.Add(time.Minute) {
				if s.until.IsZero() || m.Before(s.until) || !m.Before(back) {
					count, failing, p95 := f(int(m.Sub(t0) / time.Minute))
					n, bad, slowest = n+count, bad+count*failing, max(slowest, p95)
				}
			}
			if n > 0 {
				one.Points = append(one.Points, apm.TimePoint{Timestamp: at, RPS: n / step.Seconds(), SuccessRate: 1 - bad/n, P95Ms: slowest})
				rows = append(rows, apm.APMService{Name: name, Namespace: "shop", Environment: "prod", SpanCount: int64(n), SuccessRate: 1 - bad/n, P95Ms: slowest})
			}
		}
		series.Services = append(series.Services, one)
	}
	raw, err := json.Marshal(series)
	if p.SubAction == command.TraceListServices {
		raw, err = json.Marshal(rows)
	}
	*(out.(*json.RawMessage)) = raw
	return err
}

// calmHours 每个小时都平常；none = 主控什么都没存着
type calmHours struct{ none bool }

func (h calmHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	if h.none {
		return nil, nil
	}
	latency, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(40e6)}, []uint64{3600})
	out := &cluster.ServicesHour{}
	for _, name := range []string{"catalog", "cart", "search"} {
		out.Services = append(out.Services, apm.HourService{Hour: hour.Unix(), Name: name, Namespace: "shop", Environment: "prod",
			RequestStats: apm.RequestStats{Count: 3600, Errors: 7, MinNs: 1, MaxNs: 1e12, Latency: latency}})
	}
	return out, err
}

func between(from, to int, bad, p95 float64) minutes {
	return func(m int) (float64, float64, float64) {
		if m >= from && m < to {
			return 60, bad, p95
		}
		return 60, 0.002, 41
	}
}

// 坏过又好了的写出来，失败的在前、失败得多的在前；断之前就坏着的、回来还坏着的、坏得太短的、只高一点点的不写
func TestLook(t *testing.T) {
	calm := between(0, 0, 0, 0)
	missed := func(name string, kind aiops.Trouble, n int) aiops.MissedTrouble {
		return aiops.MissedTrouble{Subject: "shop/service/" + name + "@prod", Kind: kind, Minutes: n}
	}
	for _, c := range []struct {
		name     string
		services map[string]minutes
		hours    calmHours
		want     []aiops.MissedTrouble
	}{
		{name: "都好着", services: map[string]minutes{"catalog": calm, "cart": calm}},
		{name: "一个失败了二十分钟，调它的也跟着失败", services: map[string]minutes{"catalog": between(6, 26, 0.6, 41), "cart": between(6, 26, 0.2, 41), "search": calm},
			want: []aiops.MissedTrouble{missed("catalog", aiops.TroubleFailing, 20), missed("cart", aiops.TroubleFailing, 20)}},
		{name: "一个慢了十二分钟", services: map[string]minutes{"catalog": calm, "search": between(10, 22, 0.002, 400)}, want: []aiops.MissedTrouble{missed("search", aiops.TroubleSlow, 12)}},
		{name: "断之前就坏着的，由它自己那一起说", services: map[string]minutes{"catalog": between(-30, 20, 0.6, 41)}},
		{name: "回来还坏着的，由它自己那一起说", services: map[string]minutes{"catalog": between(20, 200, 0.6, 41)}},
		{name: "只坏了两分钟", services: map[string]minutes{"catalog": between(10, 12, 0.6, 41)}},
		{name: "只高了一点点", services: map[string]minutes{"catalog": between(10, 30, 0.006, 55)}},
		{name: "不知道平时什么样", services: map[string]minutes{"catalog": between(6, 26, 0.6, 41)}, hours: calmHours{none: true}},
	} {
		s := &station{services: c.services}
		r := NewReader(s, c.hours)
		first, err := r.Look(t.Context(), "c1", t0, back, -1)
		if err != nil || first.Settled || first.Requests == 0 || len(first.Troubles) != 0 {
			t.Fatalf("%s：第一次只数有多少个请求：%+v %v", c.name, first, err)
		}
		got, err := r.Look(t.Context(), "c1", t0, back, first.Requests)
		if err != nil || !got.Settled || !slices.Equal(got.Troubles, c.want) {
			t.Errorf("%s：%+v %v", c.name, got, err)
		}
		if s.asked != 4 {
			t.Errorf("%s：查了 %d 次", c.name, s.asked)
		}
	}
}

// 还在补的不下结论；一个请求都没补进来（采集器停了，丢了）的没有可说的，也不多查；查不了的报错
func TestLook_NotAllThereYet(t *testing.T) {
	s := &station{services: map[string]minutes{"catalog": between(6, 26, 0.6, 41)}, until: t0.Add(15 * time.Minute)}
	r := NewReader(s, calmHours{})
	first, _ := r.Look(t.Context(), "c1", t0, back, -1)
	s.until = t0.Add(30 * time.Minute)
	second, _ := r.Look(t.Context(), "c1", t0, back, first.Requests)
	if second.Settled || second.Requests <= first.Requests || len(second.Troubles) != 0 {
		t.Errorf("%+v → %+v", first, second)
	}
	lost := &station{services: s.services, until: t0}
	r = NewReader(lost, calmHours{})
	if first, _ = r.Look(t.Context(), "c1", t0, back, -1); first.Requests != 0 {
		t.Errorf("%+v", first)
	}
	if got, err := r.Look(t.Context(), "c1", t0, back, 0); err != nil || !got.Settled || len(got.Troubles) != 0 || lost.asked != 2 {
		t.Errorf("%+v %v，查了 %d 次", got, err, lost.asked)
	}
	if _, err := NewReader(&station{fails: true}, calmHours{}).Look(t.Context(), "c1", t0, back, -1); err == nil {
		t.Error("查不了要报错")
	}
}
