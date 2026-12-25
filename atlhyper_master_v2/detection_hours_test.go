package atlhyper_master_v2

import (
	"context"
	"errors"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// 主控存着的按整点小时的统计（hourstats）：放过的那几个小时从造的流量里一格格加出来；开场之前的（集群已经跑了三十天）
// 照同一套平时的样子另外造，随机数用自己的一份，不影响放的过程

// hourSettled 一个小时过去多久才读得到（真的是过去 10 分钟算定下来，后台每分钟看一次）
const hourSettled = 11 * time.Minute

// trafficHour 一个服务一个小时的合计
type trafficHour struct {
	calls, errors, logErrors int64
	sumMs                    float64
	latency                  [latencyBins]float32
}

func (h *trafficHour) add(s trafficSlot) {
	h.calls, h.errors, h.logErrors, h.sumMs = h.calls+s.calls, h.errors+s.errors, h.logErrors+s.logErrors, h.sumMs+s.sumMs
	for i, n := range s.latency {
		h.latency[i] += n
	}
}

// sceneHours 各服务放过的各小时：服务名 → 整点
type sceneHours map[string]map[int64]*trafficHour

func (all sceneHours) add(app string, at time.Time, s trafficSlot) {
	if all[app] == nil {
		all[app] = map[int64]*trafficHour{}
	}
	hour := at.Add(-sceneSlot).Truncate(time.Hour).Unix() // at 是这一格的末尾
	if all[app][hour] == nil {
		all[app][hour] = &trafficHour{}
	}
	all[app][hour].add(s)
}

// ServicesHour 主控存着的一个小时（aiops.ServiceHourReader）；还没定下来的为 nil
func (w *sceneWorld) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queriesFail {
		return nil, errors.New("存储查不了")
	}
	hour = hour.UTC().Truncate(time.Hour)
	if time.Now().Before(hour.Add(time.Hour + hourSettled)) {
		return nil, nil
	}
	out := &cluster.ServicesHour{LogsStored: true}
	for _, a := range w.apps {
		h := w.hours[a.name][hour.Unix()]
		if hour.Before(w.opened) && !hour.Before(a.born) {
			h = w.before(a, hour, nil)
		}
		if h == nil || h.calls == 0 && h.logErrors == 0 {
			continue
		}
		if h.calls > 0 {
			out.Services = append(out.Services, h.row(a, hour))
		}
		if h.logErrors > 0 {
			out.Logs = append(out.Logs, logmodel.HourLogs{Hour: hour.Unix(), Service: a.name, Namespace: a.ns, Environment: "prod", Severity: "ERROR", Count: h.logErrors})
		}
	}
	return out, nil
}

// before 开场之前的一个小时：照这个工作负载平时的样子造，五分钟一段；keep 另外收下各接口的
func (w *sceneWorld) before(a *sceneApp, hour time.Time, keep func(op int, s trafficSlot)) *trafficHour {
	seed := fnv.New64a()
	seed.Write([]byte(a.name + strconv.FormatInt(hour.Unix()-w.opened.Unix(), 10)))
	rng, h := rand.New(rand.NewPCG(w.seed, seed.Sum64())), &trafficHour{}
	const pieces = 12
	for i := range pieces {
		at := hour.Add(time.Duration(i)*time.Hour/pieces + sceneSlot)
		scale := float64(time.Hour/pieces) / float64(sceneSlot)
		busy := 1 + 0.15*(daily(at, a.swing)-1)
		rate := a.rps * daily(at, a.swing) * math.Exp(0.08*rng.NormFloat64()) * a.rate.at(at, 1)
		s := w.slotOf(rng, a, at, rate*scale, a.fails.at(at, a.failing), busy*a.slower.at(at, 1), w.uneven(rng, a, at, a.want), keep)
		s.logErrors = s.errors + poisson(rng, 0.1*scale) + poisson(rng, a.logErrors.at(at, 0)*sceneSlot.Seconds()*scale)
		if kept := w.sampled.at(at, 1); kept < 1 {
			s = s.sampled(rng, kept)
		}
		h.add(s)
	}
	return h
}

func (h *trafficHour) row(a *sceneApp, hour time.Time) apm.HourService {
	counts, lo, hi := map[uint16]uint64{}, latencyBins, 0
	for i, n := range h.latency {
		if rounded := uint64(math.Round(float64(max(n, 0)))); rounded > 0 {
			counts[apm.LatencyBucketOf(uint64(binLatency(i)*1e6))] += rounded
			lo, hi = min(lo, i), max(hi, i)
		}
	}
	buckets := make([]uint16, 0, len(counts))
	for b := range counts {
		buckets = append(buckets, b)
	}
	slices.Sort(buckets)
	each := make([]uint64, len(buckets))
	for i, b := range buckets {
		each[i] = counts[b]
	}
	encoded, err := apm.EncodeLatencyCounts(buckets, each)
	if err != nil {
		panic(err)
	}
	return apm.HourService{Hour: hour.Unix(), Name: a.name, Namespace: a.ns, Environment: "prod", K8sNamespace: a.ns, Workload: a.name,
		RequestStats: apm.RequestStats{Count: h.calls, Errors: h.errors, SumNs: uint64(h.sumMs * 1e6), MinNs: uint64(binLatency(min(lo, latencyBins-1)) * 0.98e6), MaxNs: uint64(binLatency(hi) * 1.02e6), Latency: encoded}}
}

// 情形给的按小时的统计：放过的小时与造的流量对得上；没定下来的没有；开场之前七天的每个小时都有，数与放的时候差不多
func TestSceneHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Now().Truncate(24 * time.Hour).Add(2*24*time.Hour + 9*time.Hour)))
		w, opened := newSceneWorld(7), time.Now()
		for time.Since(opened) < 80*time.Minute {
			w.fill(time.Now())
			time.Sleep(sceneSlot)
		}
		read := func(hour time.Time, app string) *apm.HourService {
			h, err := w.ServicesHour(t.Context(), "east", hour)
			if err != nil {
				t.Fatal(err)
			}
			if h == nil {
				return nil
			}
			for i := range h.Services {
				if h.Services[i].Name == app {
					return &h.Services[i]
				}
			}
			return &apm.HourService{}
		}
		p95 := func(r *apm.HourService) float64 {
			var c apm.LatencyCounts
			if err := c.Add(r.Latency, r.MinNs, r.MaxNs); err != nil {
				t.Fatal(err)
			}
			return c.QuantileMs(0.95)
		}
		if read(opened.Add(time.Hour), "checkout") != nil {
			t.Error("还没过去的小时不该读得到")
		}
		played := read(opened, "checkout")
		if want := w.hours["checkout"][opened.Unix()].calls; played.Count != want || want < 9000 || want > 20000 {
			t.Errorf("放过的那个小时 %d 个请求，应是 %d", played.Count, want)
		}
		for day := 1; day <= 7; day++ {
			before := read(opened.Add(-time.Duration(day)*24*time.Hour), "checkout")
			if ratio := p95(before) / p95(played); ratio < 0.9 || ratio > 1.1 {
				t.Errorf("%d 天前这时候的 P95 是今天的 %.2f 倍", day, ratio)
			}
			if ratio := float64(before.Count) / float64(played.Count); ratio < 0.6 || ratio > 1.2 { // 周末少三成
				t.Errorf("%d 天前这时候的请求是今天的 %.2f 倍", day, ratio)
			}
		}
	})
}
