package collectorconfig

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/common/metricnames"
)

// allIngress 认得出的几种都抓
var allIngress = ScrapeParams{Ingress: true, CiliumEnvoy: true}

func jobOf(t *testing.T, name string) scrapeJob {
	t.Helper()
	for _, k := range ingressKinds(allIngress) {
		if k.job.JobName == name {
			return k.job
		}
	}
	t.Fatalf("没有 %s", name)
	return scrapeJob{}
}

// target 一个 Pod 的一个端口照抓取规则走一遍：抓不抓、抓哪个地址。规则没写动作的是把取值写进另一个标签
func target(rules []relabelRule, labels map[string]string) (address string, ok bool) {
	labels = maps.Clone(labels)
	for _, rule := range rules {
		if rule.Action != "" {
			if !kept([]relabelRule{rule}, labels) {
				return "", false
			}
			continue
		}
		var values []string
		for _, l := range rule.SourceLabels {
			values = append(values, labels[l])
		}
		pattern := regexp.MustCompile("^(?:" + orDefault(rule.Regex, "(.*)") + ")$")
		value := strings.Join(values, ";")
		if m := pattern.FindStringSubmatchIndex(value); m != nil {
			labels[rule.TargetLabel] = string(pattern.ExpandString(nil, strings.ReplaceAll(orDefault(rule.Replacement, "$1"), "$$", "$"), value, m))
		}
	}
	return labels[labelAddress], true
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// 端口从容器的声明里认：几号都行，只看名字；没有叫 metrics 的端口（没开指标）时不抓，别的端口也不抓
func TestIngress_WhichPortIsScraped(t *testing.T) {
	pod := func(app, portName, address string) map[string]string {
		return map[string]string{labelPodPort: portName, labelAddress: address, labelPodIP: "10.0.0.7", labelPodApp: app, labelPodNode: "node-1"}
	}
	for name, tc := range map[string]struct {
		job    string
		labels map[string]string
		want   string // 空 = 不抓
	}{
		"ingress-nginx 开了指标":  {metricnames.IngressJobNginx, pod("", "metrics", "10.0.0.7:10254"), "10.0.0.7:10254"},
		"ingress-nginx 的网页端口": {metricnames.IngressJobNginx, pod("", "https", "10.0.0.7:443"), ""},
		"Traefik，端口改过":        {metricnames.IngressJobTraefik, pod("", "metrics", "10.0.0.7:8082"), "10.0.0.7:8082"},
		"Traefik 的网页端口":       {metricnames.IngressJobTraefik, pod("", "websecure", "10.0.0.7:8443"), ""},
		"Cilium，没有声明端口":       {metricnames.IngressJobCilium, pod("cilium-envoy", "", "10.0.0.7"), "10.0.0.7:9964"},
		"Cilium，声明了、改过":       {metricnames.IngressJobCilium, pod("cilium-envoy", "envoy-metrics", "10.0.0.7:9999"), "10.0.0.7:9999"},
		"Cilium，放在代理里的":       {metricnames.IngressJobCilium, pod("cilium", "envoy-metrics", "10.0.0.7:9964"), "10.0.0.7:9964"},
		"Cilium 代理自己的指标":      {metricnames.IngressJobCilium, pod("cilium", "prometheus", "10.0.0.7:9962"), ""},
	} {
		got, _ := target(jobOf(t, tc.job).Relabel, tc.labels)
		if got != tc.want {
			t.Errorf("%s：抓 %q，要 %q", name, got, tc.want)
		}
	}
}

// 找谁由 K8s 那边挑：不带条件的话，整个集群的 Pod 都要放进采集器的内存
func TestIngress_SelectsPodsOnTheServer(t *testing.T) {
	for _, k := range ingressKinds(allIngress) {
		for _, d := range k.job.Discovery {
			if len(d.Selectors) != 1 || d.Selectors[0].Label == "" || d.Selectors[0].Role != d.Role {
				t.Errorf("%s：没有带条件 %+v", k.job.JobName, d)
			}
		}
	}
}

// 抓到的一条序列换完是什么名字、带哪些标签
func TestIngress_Normalized(t *testing.T) {
	nginx := map[string]string{"namespace": "shop", "service": "checkout", "ingress": "shop-web", "method": "GET", "path": "/", "host": "shop.example.com",
		"canary": "", "controller_pod": "ingress-nginx-controller-abc", "node": "node-1"}
	with := func(base map[string]string, more ...string) map[string]string {
		out := maps.Clone(base)
		for i := 0; i+1 < len(more); i += 2 {
			out[more[i]] = more[i+1]
		}
		return out
	}
	traefik := map[string]string{"service": "shop-checkout-8080@kubernetes", "method": "GET", "protocol": "http", "node": "node-1"}
	envoy := map[string]string{"envoy_cluster_name": "ingress/cilium-gateway-public/shop_checkout_8080", "node": "node-1"}
	for name, tc := range map[string]struct {
		job, metric string
		labels      map[string]string
		want        string
		wantLabels  map[string]string // nil = 不要
	}{
		"nginx 的请求数": {metricnames.IngressJobNginx, "nginx_ingress_controller_requests", with(nginx, "status", "503"),
			metricnames.MetricIngressRequests, map[string]string{"namespace": "shop", "service": "checkout", "route": "shop-web", "status_class": "5"}},
		"nginx 只报状态码类别的": {metricnames.IngressJobNginx, "nginx_ingress_controller_requests", with(nginx, "status", "2xx"),
			metricnames.MetricIngressRequests, map[string]string{"namespace": "shop", "service": "checkout", "route": "shop-web", "status_class": "2"}},
		"nginx 的耗时": {metricnames.IngressJobNginx, "nginx_ingress_controller_request_duration_seconds", with(nginx, "status", "200"),
			metricnames.MetricIngressDuration, map[string]string{"namespace": "shop", "service": "checkout", "route": "shop-web"}},
		"nginx 默认的 404 页":  {metricnames.IngressJobNginx, "nginx_ingress_controller_requests", map[string]string{"status": "404", "service": ""}, "", nil},
		"nginx 默认的 404，横线": {metricnames.IngressJobNginx, "nginx_ingress_controller_requests", map[string]string{"status": "404", "service": "-", "namespace": "-"}, "", nil},
		"nginx 自己的 CPU":    {metricnames.IngressJobNginx, "process_cpu_seconds_total", map[string]string{"node": "node-1"}, metricnames.MetricIngressSeen, map[string]string{"node": "node-1"}},
		"nginx 的别的指标":      {metricnames.IngressJobNginx, "nginx_ingress_controller_bytes_sent_sum", nginx, "", nil},
		"Traefik 的请求数": {metricnames.IngressJobTraefik, "traefik_service_requests_total", with(traefik, "code", "404"),
			metricnames.MetricIngressRequests, map[string]string{"service": "shop-checkout-8080@kubernetes", "status_class": "4"}},
		"Traefik 的耗时": {metricnames.IngressJobTraefik, "traefik_service_request_duration_seconds", with(traefik, "code", "200"),
			metricnames.MetricIngressDuration, map[string]string{"service": "shop-checkout-8080@kubernetes"}},
		"Traefik 的长连接":   {metricnames.IngressJobTraefik, "traefik_service_request_duration_seconds", with(traefik, "code", "101", "protocol", "websocket"), "", nil},
		"Traefik 入口那一层的": {metricnames.IngressJobTraefik, "traefik_entrypoint_requests_total", map[string]string{"code": "200", "entrypoint": "web"}, "", nil},
		"Cilium 的请求数": {metricnames.IngressJobCilium, "envoy_cluster_upstream_rq_xx", with(envoy, "envoy_response_code_class", "2"),
			metricnames.MetricIngressRequests, map[string]string{"namespace": "shop", "service": "checkout", "port": "8080", "status_class": "2", "node": "node-1"}},
		"Cilium 的耗时": {metricnames.IngressJobCilium, "envoy_cluster_upstream_rq_time", envoy,
			metricnames.MetricIngressDuration, map[string]string{"namespace": "shop", "service": "checkout", "port": "8080", "node": "node-1"}},
	} {
		series := with(tc.labels, labelMetricName, tc.metric)
		if strings.HasSuffix(tc.metric, "_seconds") || strings.HasSuffix(tc.metric, "_time") {
			series[labelMetricName] += "_bucket" // 抓的时候还是三样
		}
		if ok := kept(jobOf(t, tc.job).MetricRelabel, series); ok != (tc.wantLabels != nil) {
			t.Errorf("%s：留下 = %v", name, ok)
			continue
		}
		if tc.wantLabels == nil {
			continue
		}
		gotName, got := normalized(t, tc.metric, tc.labels)
		if gotName != tc.want || !maps.Equal(got, tc.wantLabels) {
			t.Errorf("%s：换成了 %s %v\n要 %s %v", name, gotName, got, tc.want, tc.wantLabels)
		}
	}
}

// 秒的那几种连边界一起换成毫秒，在合并之后、换名字之前；Cilium 本来就是毫秒，不能再乘
func TestIngress_SecondsBecomeMilliseconds(t *testing.T) {
	statements := normalizeIngress(ingressKinds(allIngress)).Metrics[1].Statements
	position := func(prefix, metric string) int {
		return slices.IndexFunc(statements, func(s string) bool {
			return strings.HasPrefix(s, prefix) && strings.HasSuffix(s, `where name == "`+metric+`"`)
		})
	}
	for _, metric := range []string{"nginx_ingress_controller_request_duration_seconds", "traefik_service_request_duration_seconds"} {
		sum, scale, name := position("aggregate_on_attributes(", metric), position(`scale_metric(1000.0, "ms")`, metric), position("set(name,", metric)
		if sum < 0 || scale < sum || name < scale {
			t.Errorf("%s：合并 %d、换算 %d、换名字 %d", metric, sum, scale, name)
		}
	}
	if position("scale_metric(", "envoy_cluster_upstream_rq_time") >= 0 {
		t.Error("Cilium 的桶本来就是毫秒")
	}
}

// 这几条语句的写法照 pkg/ottl；出现不认识的写法时失败，要先照它补上
var (
	firstDigit  = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], Substring\(attributes\["([^"]+)"\], 0, 1\)\) where metric\.name == "([^"]+)" and attributes\["([^"]+)"\] != nil$`)
	copyFor     = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], attributes\["([^"]+)"\]\) where (?:IsMatch\(metric\.name, "([^"]+)"\) and )?attributes\["([^"]+)"\] != nil$`)
	replaceIn   = regexp.MustCompile(`^replace_pattern\(attributes\["([^"]+)"\], ("(?:\\.|[^"\\])*"), ""\) where attributes\["([^"]+)"\] != nil$`)
	extractFor  = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], ExtractPatterns\(attributes\["([^"]+)"\], ("(?:\\.|[^"\\])*")\)\["([^"]+)"\]\) where attributes\["([^"]+)"\] != nil$`)
	aggregation = regexp.MustCompile(`^aggregate_on_attributes\("sum", \[([^\]]+)\]\) where name == "([^"]+)"$`)
)

// normalized 一条序列经过换名字的语句之后的名字与标签；没有值的标签抓取时就不带
func normalized(t *testing.T, name string, labels map[string]string) (string, map[string]string) {
	t.Helper()
	attrs := maps.Clone(labels)
	maps.DeleteFunc(attrs, func(_, v string) bool { return v == "" })
	groups := normalizeIngress(ingressKinds(allIngress)).Metrics
	for _, s := range groups[0].Statements {
		if m := firstDigit.FindStringSubmatch(s); m != nil {
			if name == m[3] && attrs[m[4]] != "" {
				attrs[m[1]] = attrs[m[2]][:1]
			}
		} else if m := copyFor.FindStringSubmatch(s); m != nil {
			if attrs[m[4]] != "" && (m[3] == "" || regexp.MustCompile(m[3]).MatchString(name)) {
				attrs[m[1]] = attrs[m[2]]
			}
		} else if m := replaceIn.FindStringSubmatch(s); m != nil {
			if attrs[m[3]] != "" {
				attrs[m[1]] = regexp.MustCompile(ottlString(t, m[2])).ReplaceAllString(attrs[m[1]], "")
			}
		} else if m := extractFor.FindStringSubmatch(s); m != nil {
			if attrs[m[5]] != "" {
				pattern := regexp.MustCompile(ottlString(t, m[3]))
				if found := pattern.FindStringSubmatch(attrs[m[2]]); found != nil {
					attrs[m[1]] = found[pattern.SubexpIndex(m[4])]
				}
			}
		} else if m := deleteAttr.FindStringSubmatch(s); m != nil {
			delete(attrs, m[1])
		} else {
			t.Fatalf("不认识的语句，这里的模拟要跟着改：%s", s)
		}
	}
	for _, s := range groups[1].Statements {
		if m := aggregation.FindStringSubmatch(s); m != nil {
			if name == m[2] {
				maps.DeleteFunc(attrs, func(k, _ string) bool { return !strings.Contains(m[1], `"`+k+`"`) })
			}
		} else if m := rename.FindStringSubmatch(s); m != nil {
			if name == m[2] {
				name = m[1]
			}
		} else if !scales.MatchString(s) {
			t.Fatalf("不认识的语句，这里的模拟要跟着改：%s", s)
		}
	}
	return name, attrs
}

// Cilium 的 Gateway 在哪个命名空间里都认得，名字拆得出后端的命名空间、服务、端口；Envoy 自己的别的连接不要
func TestIngress_CiliumBackendNames(t *testing.T) {
	keep := jobOf(t, metricnames.IngressJobCilium).MetricRelabel
	for cluster, want := range map[string][3]string{
		"ingress/cilium-gateway-public/shop_checkout_8080":     {"shop", "checkout", "8080"},
		"gateways/cilium-gateway-edge/billing_ledger-api_9000": {"billing", "ledger-api", "9000"},
		"kube-system/cilium-gateway-a-b/shop_web_80":           {"shop", "web", "80"},
		"kube-system/cilium-ingress/shop_web_80":               {}, // Cilium 的 Ingress，不是 Gateway
		"xds-grpc-cilium":                                      {},
		"egress-cluster-tls":                                   {},
	} {
		got := kept(keep, map[string]string{labelMetricName: "envoy_cluster_upstream_rq_xx", "envoy_cluster_name": cluster})
		if got != (want[1] != "") {
			t.Errorf("%s 留下 = %v", cluster, got)
		}
		if !got {
			continue
		}
		_, labels := normalized(t, "envoy_cluster_upstream_rq_xx", map[string]string{"envoy_cluster_name": cluster})
		if have := [3]string{labels["namespace"], labels["service"], labels["port"]}; have != want {
			t.Errorf("%s 拆成 %q，要 %q", cluster, have, want)
		}
	}
}

// 「没有读数」的点不入库：抓取失败一次，累积计数会从 0 跳回原来的数
func TestIngress_DropsPointsWithoutReading(t *testing.T) {
	c := sampleParams().layout()
	for id, pl := range c.Service.Pipelines {
		if !slices.ContainsFunc(pl.Receivers, func(r string) bool { return strings.HasPrefix(r, "prometheus") }) {
			continue
		}
		drops := slices.ContainsFunc(pl.Processors, func(p string) bool {
			switch f := c.Processors[p].(type) {
			case unwritableFilter:
				return slices.Contains(f.Metrics, noReading)
			case metricFilter:
				return slices.Contains(f.Conditions, noReading)
			}
			return false
		})
		if !drops {
			t.Errorf("%s：抓来的「没有读数」的点没有滤掉", id)
		}
	}
}
