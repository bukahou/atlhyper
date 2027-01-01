package podmetrics

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func cpuLimited(name, limit string) cluster.ContainerDetail {
	c := cluster.ContainerDetail{Name: name}
	if limit != "" {
		c.Limits = map[string]string{"cpu": limit}
	}
	return c
}

func throttlingOf(t *testing.T, containers []cluster.ContainerDetail, reply metrics.PodSeries, metric string) *model.PodThrottling {
	t.Helper()
	svc := newTestService(&fakeSource{reply: reply})
	svc.snaps.(fakeSnaps).snap.Deployments[0].Template = cluster.PodTemplate{Containers: containers}
	out, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "deployment", "checkout", metric, hour())
	if err != nil {
		t.Fatal(err)
	}
	return out.Throttling
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 说得出是哪个容器、占多少、哪个 Pod 最厉害；没有设上限的与设了却没有采到的分开说
func TestThrottling_ByContainer(t *testing.T) {
	row := func(pod, container string, periods, throttled, seconds float64) metrics.ContainerThrottling {
		return metrics.ContainerThrottling{Namespace: "shop", Pod: pod, Container: container, Periods: periods, ThrottledPeriods: throttled, ThrottledSeconds: seconds}
	}
	got := throttlingOf(t, []cluster.ContainerDetail{cpuLimited("proxy", "100m"), cpuLimited("app", "1"), cpuLimited("logger", ""), cpuLimited("init-later", "1"), cpuLimited("idle", "1")},
		metrics.PodSeries{Throttling: []metrics.ContainerThrottling{
			row("checkout-1", "app", 1000, 50, 4), row("checkout-2", "app", 1000, 350, 30), // 合起来 20%，最厉害的 35%
			row("checkout-1", "proxy", 2000, 6, 0.2), // 0.3%：当成没有被限
			row("checkout-1", "idle", 0, 0, 0),       // 一直闲着：一段都没有
		}}, metrics.PodMetricCPU)
	const want = `{"status":"measured","level":"high","containers":[` +
		`{"name":"app","status":"measured","level":"high","pct":20,"worstPod":"checkout-2","worstPct":35,"stoppedSeconds":34},` +
		`{"name":"proxy","status":"measured","level":"none","pct":0.3,"worstPod":"checkout-1","worstPct":0.3,"stoppedSeconds":0.2},` +
		`{"name":"idle","status":"measured","level":"none","pct":0,"worstPod":"checkout-1","worstPct":0,"stoppedSeconds":0},` +
		`{"name":"logger","status":"no_limit","level":null,"pct":null,"worstPod":null,"worstPct":null,"stoppedSeconds":null},` +
		`{"name":"init-later","status":"no_data","level":null,"pct":null,"worstPod":null,"worstPct":null,"stoppedSeconds":null}]}`
	if s := asJSON(t, got); s != want {
		t.Errorf("得到 %s\n要   %s", s, want)
	}
}

// 「没有上限」「没有采到」「没查到」「旧版不带」是四回事，⛔ 都不说成没有被限
func TestThrottling_WithoutNumbers(t *testing.T) {
	limited, unlimited := []cluster.ContainerDetail{cpuLimited("app", "1")}, []cluster.ContainerDetail{cpuLimited("app", "")}
	none := []metrics.ContainerThrottling{}
	for _, tc := range []struct {
		name       string
		containers []cluster.ContainerDetail
		reply      metrics.PodSeries
		metric     string
		want       string // 空的 = 整项没有
	}{
		{"都没有上限", unlimited, metrics.PodSeries{Throttling: none}, metrics.PodMetricCPU, model.ThrottlingNoLimit},
		{"有上限、没有采到", limited, metrics.PodSeries{Throttling: none}, metrics.PodMetricCPU, model.ThrottlingNoData},
		{"一个有上限没采到、一个没上限", append(limited, unlimited...), metrics.PodSeries{Throttling: none}, metrics.PodMetricCPU, model.ThrottlingNoData},
		{"查询失败", limited, metrics.PodSeries{ThrottlingFailed: true}, metrics.PodMetricCPU, model.ThrottlingFailed},
		{"旧版 Station", limited, metrics.PodSeries{}, metrics.PodMetricCPU, ""},
		{"内存曲线", limited, metrics.PodSeries{}, metrics.PodMetricMemory, ""},
	} {
		got := throttlingOf(t, tc.containers, tc.reply, tc.metric)
		if tc.want == "" {
			if got != nil {
				t.Errorf("%s：不该有这一项：%s", tc.name, asJSON(t, got))
			}
		} else if got == nil || got.Status != tc.want || got.Level != nil || got.Containers == nil {
			t.Errorf("%s：得到 %s，要 %s", tc.name, asJSON(t, got), tc.want)
		}
	}
}

// 单个 Pod：上限看快照里这个 Pod 的；已经不在快照里的旧 Pod，采到了什么就说什么
func TestThrottling_OnePod(t *testing.T) {
	src := &fakeSource{reply: metrics.PodSeries{Throttling: []metrics.ContainerThrottling{{Pod: "checkout-old-zzzzz", Container: "app", Periods: 10, ThrottledPeriods: 1}}}}
	out, err := newTestService(src).PodSeries(context.Background(), "c1", "shop", "checkout-old-zzzzz", metrics.PodMetricCPU, hour())
	if err != nil || out.Throttling == nil || out.Throttling.Status != model.ThrottlingMeasured || *out.Throttling.Containers[0].Pct != 10 {
		t.Errorf("%s %v", asJSON(t, out), err)
	}
	src.reply.Throttling = []metrics.ContainerThrottling{}
	if out, _ = newTestService(src).PodSeries(context.Background(), "c1", "shop", "checkout-old-zzzzz", metrics.PodMetricCPU, hour()); out.Throttling.Status != model.ThrottlingNoData {
		t.Errorf("不在快照里、也没有采到：说不出有没有上限，按没有采到：%s", asJSON(t, out.Throttling))
	}
}
