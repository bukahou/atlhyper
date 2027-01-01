//go:build realstore

package storetest

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/common/metricnames"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// traffic 假的入口的一条计数器：一组标签、来了多少请求、每个多久（秒）
type traffic struct {
	labels   string
	requests int
	seconds  float64
}

// fakeIngress 一种入口的指标页，写法照各自的程序
type fakeIngress struct {
	requests, duration string    // 请求数与耗时的指标名
	bounds             []float64 // 桶的边界，用它自己的单位
	perSecond          float64   // 一秒是它的几个单位
	countLabel         func(labels string) string
	always             string // 没有请求时也有的那几行

	mu      sync.Mutex
	series  []traffic
	broken  bool
	scraped int
}

func (f *fakeIngress) add(more ...traffic) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range more {
		if i := slices.IndexFunc(f.series, func(s traffic) bool { return s.labels == m.labels }); i >= 0 {
			f.series[i].requests += m.requests
			continue
		}
		f.series = append(f.series, m)
	}
}

func (f *fakeIngress) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeIngress) times() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scraped
}

func (f *fakeIngress) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scraped++
	if f.broken {
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	var b strings.Builder
	b.WriteString(f.always)
	if len(f.series) > 0 {
		fmt.Fprintf(&b, "# TYPE %s counter\n", f.requests)
		for _, s := range f.series {
			fmt.Fprintf(&b, "%s{%s} %d\n", f.requests, f.countLabel(s.labels), s.requests)
		}
		fmt.Fprintf(&b, "# TYPE %s histogram\n", f.duration)
		for _, s := range f.series {
			took := s.seconds * f.perSecond
			for _, bound := range f.bounds {
				within := 0
				if took <= bound {
					within = s.requests
				}
				fmt.Fprintf(&b, "%s_bucket{%s,le=\"%g\"} %d\n", f.duration, s.labels, bound, within)
			}
			fmt.Fprintf(&b, "%s_bucket{%s,le=\"+Inf\"} %d\n%s_sum{%s} %g\n%s_count{%s} %d\n", f.duration, s.labels, s.requests, f.duration, s.labels, took*float64(s.requests), f.duration, s.labels, s.requests)
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

const processAlways = "# TYPE process_cpu_seconds_total counter\nprocess_cpu_seconds_total 12.5\n"

func same(labels string) string { return labels }

func nginxLabels(ingress, method, path, status string) string {
	return fmt.Sprintf(`canary="",controller_class="k8s.io/ingress-nginx",controller_pod="c-1",host="shop.example.com",ingress="%s",method="%s",namespace="shop",path="%s",service="web",status="%s"`, ingress, method, path, status)
}

func traefikLabels(method, code string) string {
	return fmt.Sprintf(`code="%s",method="%s",protocol="http",service="shop-orders-8080@kubernetes"`, code, method)
}

func envoyLabels(gateway, port, class string) string {
	return fmt.Sprintf(`envoy_response_code_class="%s",envoy_cluster_name="ingress/cilium-gateway-%s/shop_cart_%s"`, class, gateway, port)
}

// newFakes 三种入口，边界是各自的默认值
func newFakes() map[string]*fakeIngress {
	envoyAlways := "# TYPE envoy_cluster_upstream_rq_timeout counter\nenvoy_cluster_upstream_rq_timeout{envoy_cluster_name=\"ingress/cilium-gateway-public/shop_cart_8080\"} 0\n"
	return map[string]*fakeIngress{
		metricnames.IngressJobNginx: {requests: "nginx_ingress_controller_requests", duration: "nginx_ingress_controller_request_duration_seconds",
			bounds: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}, perSecond: 1, countLabel: same, always: processAlways},
		metricnames.IngressJobTraefik: {requests: "traefik_service_requests_total", duration: "traefik_service_request_duration_seconds",
			bounds: []float64{.1, .3, 1.2, 5}, perSecond: 1, countLabel: same, always: processAlways},
		metricnames.IngressJobCilium: {requests: "envoy_cluster_upstream_rq_xx", duration: "envoy_cluster_upstream_rq_time",
			bounds: []float64{.5, 1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000}, perSecond: 1000, countLabel: same, always: envoyAlways},
	}
}

// playIngress 按次序：装好了还没有请求 → 头一批（带着头一批 5xx）→ 又来一批 → 抓不到几次 → 恢复、一个新请求都没有 → 入口重启、从零数起再来几个
func playIngress(t testing.TB, fakes map[string]*fakeIngress) {
	t.Helper()
	nginx, traefik, cilium := fakes[metricnames.IngressJobNginx], fakes[metricnames.IngressJobTraefik], fakes[metricnames.IngressJobCilium]
	scrapes := func(n int) {
		for name, f := range fakes {
			from := f.times()
			waitFor(t, name+" 没有人来抓", time.Minute, func() bool { return f.times() >= from+n })
		}
	}
	scrapes(3)
	nginx.add(traffic{nginxLabels("web-a", "GET", "/", "200"), 60, .02}, traffic{nginxLabels("web-a", "POST", "/api", "500"), 10, .4}, traffic{nginxLabels("web-b", "GET", "/", "200"), 30, .02})
	traefik.add(traffic{traefikLabels("GET", "200"), 80, .05}, traffic{traefikLabels("POST", "502"), 20, .05})
	cilium.add(traffic{envoyLabels("public", "8080", "2"), 50, .03}, traffic{envoyLabels("internal", "8080", "2"), 25, .03}, traffic{envoyLabels("public", "9090", "5"), 5, .03})
	scrapes(3)
	nginx.add(traffic{nginxLabels("web-a", "GET", "/", "200"), 40, .02})
	traefik.add(traffic{traefikLabels("GET", "200"), 100, .05})
	cilium.add(traffic{envoyLabels("public", "8080", "2"), 20, .03})
	scrapes(3)
	for _, f := range fakes {
		f.set(func() { f.broken = true })
	}
	scrapes(3)
	for _, f := range fakes {
		f.set(func() { f.broken = false })
	}
	scrapes(3)
	nginx.set(func() { nginx.series = nil })
	scrapes(2)
	nginx.add(traffic{nginxLabels("web-a", "GET", "/", "200"), 7, .02})
	scrapes(2)
}

// ingressWant 每个后端该有的数：个数一个不多一个不少，耗时是毫秒
var ingressWant = map[string]struct {
	requests, errors int64
	averageMs        float64
	p95              [2]float64 // 落在这一段里
	coarse           bool
}{
	"shop/web":    {147, 10, (137*20 + 10*400) / 147.0, [2]float64{250, 500}, false}, // 5% 以上是 400 毫秒的
	"shop/orders": {200, 20, 50, [2]float64{0, 100}, true},
	"shop/cart":   {100, 5, 30, [2]float64{25, 50}, false},
}

// checkIngress 几个查询说的是同一回事，而且与打进去的一致
func checkIngress(t *testing.T, repo repository.SLOQueryRepository, now time.Time) {
	t.Helper()
	ctx := context.Background()
	items, _, err := repo.ListIngressSLO(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(ingressWant) {
		t.Errorf("有 %d 个后端，要 %d 个：%+v", len(items), len(ingressWant), items)
	}
	for _, it := range items {
		want, ok := ingressWant[it.ServiceKey]
		if !ok {
			t.Errorf("多出来的后端 %s", it.ServiceKey)
			continue
		}
		var inBuckets int64
		for _, b := range it.LatencyBuckets {
			inBuckets += b.Count
		}
		if it.TotalRequests != want.requests || it.TotalErrors != want.errors || inBuckets != want.requests {
			t.Errorf("%s：请求 %d、失败 %d、耗时分布里 %d，要 %d、%d、%d", it.ServiceKey, it.TotalRequests, it.TotalErrors, inBuckets, want.requests, want.errors, want.requests)
		}
		if math.Abs(it.AvgMs-want.averageMs) > 0.05 || it.P95Ms <= want.p95[0] || it.P95Ms > want.p95[1] || it.LatencyCoarse != want.coarse {
			t.Errorf("%s：平均 %v 毫秒、P95 %v 毫秒、分得很粗 = %v，要 %.2f、%v、%v", it.ServiceKey, it.AvgMs, it.P95Ms, it.LatencyCoarse, want.averageMs, want.p95, want.coarse)
		}
	}
	history, err := repo.GetIngressSLOHistory(ctx, time.Hour, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	series, err := repo.IngressSeries(ctx, now.Add(-time.Hour), now.Add(time.Minute), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for name, points := range map[string][]slo.SLOHistoryPoint{"按格的历史": history, "按起止取的": series} {
		requests, errors := map[string]int64{}, map[string]int64{}
		for _, p := range points {
			requests[p.ServiceKey] += p.TotalRequests
			errors[p.ServiceKey] += p.TotalErrors
			if name == "按格的历史" && p.TotalRequests > 0 && p.P95Ms <= 0 {
				t.Errorf("%s：%s 在 %s 有 %d 个请求，没有 P95", name, p.ServiceKey, p.Timestamp, p.TotalRequests)
			}
		}
		for key, want := range ingressWant {
			if requests[key] != want.requests || errors[key] != want.errors {
				t.Errorf("%s：%s 各格相加 %d、失败 %d，要 %d、%d", name, key, requests[key], errors[key], want.requests, want.errors)
			}
		}
	}
}

// checkIngressScrapes 每种入口各找到一个实例，都抓得到，各有一个后端
func checkIngressScrapes(t *testing.T, repo repository.StoredDataRepository) {
	t.Helper()
	got, err := repo.IngressScrapes(context.Background(), cluster.EnvironmentIngressWindow)
	if err != nil {
		t.Fatal(err)
	}
	want := []cluster.IngressScrape{{Kind: cluster.IngressCilium, Reached: 1, Backends: 1}, {Kind: cluster.IngressNginx, Reached: 1, Backends: 1}, {Kind: cluster.IngressTraefik, Reached: 1, Backends: 1}}
	if !slices.Equal(got, want) {
		t.Errorf("得到 %+v，要 %+v", got, want)
	}
}

func serveFakes(t testing.TB, fakes map[string]*fakeIngress) map[string]string {
	t.Helper()
	targets := map[string]string{}
	for job, f := range fakes {
		server := httptest.NewServer(f)
		t.Cleanup(server.Close)
		targets[job] = strings.TrimPrefix(server.URL, "http://")
	}
	return targets
}
