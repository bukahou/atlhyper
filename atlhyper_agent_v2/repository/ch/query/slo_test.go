package query

import (
	"strings"
	"testing"
)

// ──────────────────────────────────────────────────────────────
// 抽象契约守护 —— 本文件最重要的测试
// ──────────────────────────────────────────────────────────────

// vendorNames 是各 ingress / mesh 实现的专属标识。
//
// SLO 查询必须只认 ingress_* 契约，不得出现任何实现的名字 ——
// 否则换 ingress 实现时 Agent 代码就得跟着改，抽象即失效。
//
// 历史：Ingress 一路曾硬编码 traefik_service_requests_total 与
// Attributes['code']，Traefik 从集群移除后 SLO 页长期空白且无人察觉。
// Mesh 一路因为做了 mesh_request_total 契约，Istio 装了又拆都未伤及代码。
// 本测试把"照正例做"变成编译期之后的强制约束。
var vendorNames = []string{
	"traefik", "envoy", "istio", "linkerd", "nginx", "haproxy",
	"contour", "kong", "cilium", "hubble", "gateway-api",
}

// TestIngressSQL_NoVendorNames 断言 Ingress SLO 的 SQL 不含实现专属名。
func TestIngressSQL_NoVendorNames(t *testing.T) {
	queries := map[string]string{
		"count":   buildIngressCountQuery("AND TimeUnix > now() - INTERVAL 5 MINUTE"),
		"latency": buildIngressLatencyQuery("AND TimeUnix > now() - INTERVAL 5 MINUTE", 60),
		"history": buildIngressHistoryQuery("AND TimeUnix > now() - INTERVAL 1 DAY", 300),
		"summary": buildIngressTotalsQuery("AND TimeUnix > now() - INTERVAL 5 MINUTE"),
	}
	for name, q := range queries {
		lower := strings.ToLower(q)
		for _, vendor := range vendorNames {
			if strings.Contains(lower, vendor) {
				t.Errorf("%s 查询含实现专属名 %q —— 抽象失效，换 ingress 实现时此处会断\nSQL:\n%s",
					name, vendor, q)
			}
		}
	}
}

// TestIngressSQL_UsesContractNames 断言使用的是契约定义的指标名与 label。
func TestIngressSQL_UsesContractNames(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{
			"计数查询",
			buildIngressCountQuery(""),
			[]string{MetricIngressRequests, "status_class", "namespace", "service"},
		},
		{
			"延迟查询",
			buildIngressLatencyQuery("", 60),
			[]string{MetricIngressDuration, "namespace", "service"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, want := range tt.want {
				if !strings.Contains(tt.query, want) {
					t.Errorf("查询缺少契约标识 %q\nSQL:\n%s", want, tt.query)
				}
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────
// serviceKey
// ──────────────────────────────────────────────────────────────

// 服务标识的格式与测试在 model_v3/slo（ServiceKey），Agent 与 Master 共用。

// ──────────────────────────────────────────────────────────────
// 单位：契约桶为毫秒，P*Ms 字段直接取用，不得二次换算
// ──────────────────────────────────────────────────────────────

// TestHistToLatency_BucketsAreMilliseconds 锁定单位约定。
//
// 秒的那几种入口在采集那一侧就换成了毫秒：这里再 ×1000 的话 P99 会放大一千倍
// （65ms 显示成 65000ms），而这不会导致任何报错，只是数字离谱。
func TestHistToLatency_BucketsAreMilliseconds(t *testing.T) {
	// 桶边界 [0.5, 1, 5, 10, 25, 50] 毫秒，全部请求落在 (10, 25] 这一桶
	hist := &svcHistogram{}
	hist.buckets.Add([]float64{0.5, 1, 5, 10, 25, 50}, []uint64{0, 0, 0, 0, 100, 0, 0})
	p50, _, _, p99, buckets := histToLatency(hist)

	if p50 < 10 || p50 > 25 {
		t.Errorf("P50 = %v，应落在 (10,25] 毫秒区间内；若约为 %v 则说明发生了秒→毫秒的重复换算", p50, p50/1000)
	}
	if p99 < 10 || p99 > 25 {
		t.Errorf("P99 = %v，应落在 (10,25] 毫秒区间内", p99)
	}
	if len(buckets) == 0 {
		t.Fatal("buckets 为空")
	}
	if buckets[0].LE != 0.5 {
		t.Errorf("首桶 LE = %v, want 0.5（契约单位毫秒，不再 ×1000）", buckets[0].LE)
	}
}

// ──────────────────────────────────────────────────────────────
// 错误判定：契约用 status_class，不是精确状态码
// ──────────────────────────────────────────────────────────────

func TestIsErrorStatusClass(t *testing.T) {
	tests := []struct {
		class string
		want  bool
	}{
		{"5", true},  // 服务端错误计入 SLO 违约
		{"4", false}, // 客户端错误不计（用户输入问题非服务质量问题）
		{"2", false},
		{"3", false},
		{"1", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isErrorStatusClass(tt.class); got != tt.want {
			t.Errorf("isErrorStatusClass(%q) = %v, want %v", tt.class, got, tt.want)
		}
	}
}

// ──────────────────────────────────────────────────────────────
// 平均延迟：由 histogram 的 Sum/Count 求得，而非从桶估算
// ──────────────────────────────────────────────────────────────

// TestHistAvgMs 验证均值取自 Sum/Count。
//
// 桶只能给出分位数的近似（受桶宽限制），但 Envoy 同时导出了 Sum 与 Count，
// 两者相除是【精确】均值。此前 avgMs 恒为 0 —— 数据一直在，只是没用上。
func TestHistAvgMs(t *testing.T) {
	tests := []struct {
		name  string
		sum   float64
		count uint64
		want  float64
	}{
		{"正常均值", 1665997.8, 32900, 50.64},
		{"零请求", 0, 0, 0}, // 不得除零
		{"单请求", 42, 1, 42},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &svcHistogram{sum: tt.sum, count: tt.count}
			if got := histAvgMs(h); got != tt.want {
				t.Errorf("histAvgMs(sum=%v,count=%v) = %v, want %v", tt.sum, tt.count, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────
// 多实例聚合
// ──────────────────────────────────────────────────────────────
//
// cilium-envoy 是 DaemonSet，每个节点一个实例，各自维护独立的累积计数器。
// 2026-08-23 实测：两个实例（12327 与 4556）在同一分区里按时间交错排序，
// 每次切换实例都产生 ±7771 的假 delta —— 5 分钟真实 10 个请求被算成 238679，
// 偏差 24000 倍，同时让 histogram 的差值变负、P95 恒为 0。
//
// 因此所有跨时间做差的查询都必须先按实例分区。

func TestIngressSQL_PartitionsByInstance(t *testing.T) {
	cases := map[string]string{
		"count":   buildIngressCountQuery("AND 1=1"),
		"history": buildIngressHistoryQuery("AND 1=1", 60),
		"latency": buildIngressLatencyQuery("AND 1=1", 60),
	}
	for name, q := range cases {
		if !strings.Contains(q, labelInstance) {
			t.Errorf("%s 查询未按实例区分（缺 %s）—— 多个 envoy 实例的计数器会互相污染", name, labelInstance)
		}
	}
}

// 计数类查询必须在 PARTITION BY 里带上实例，光在 SELECT 里出现没有用。
func TestIngressSQL_InstanceInPartitionClause(t *testing.T) {
	for name, q := range map[string]string{
		"count":   buildIngressCountQuery("AND 1=1"),
		"history": buildIngressHistoryQuery("AND 1=1", 60),
	} {
		idx := strings.Index(q, "(PARTITION BY ResourceAttributes") // 取前一个样本的那一处
		if idx < 0 {
			t.Fatalf("%s 查询没有 PARTITION BY", name)
		}
		end := strings.Index(q[idx:], "ORDER BY")
		if end < 0 {
			t.Fatalf("%s 的 PARTITION BY 后没有 ORDER BY", name)
		}
		// 端口与路由也是：少一个，两条各自累积的计数器会混在一起做差
		for _, label := range []string{labelInstance, "'namespace'", "'service'", "'port'", "'route'", "'status_class'"} {
			if !strings.Contains(q[idx:idx+end], label) {
				t.Errorf("%s 的 PARTITION BY 子句里没有 %s:\n%s", name, label, q[idx:idx+end])
			}
		}
	}
}

// 超出最后一个边界的那一桶标 inf（上界取最后一个边界），不再写成 LE 0（会排到最前面、显示成「≤0 毫秒」）
func TestHistToLatency_OverflowBucket(t *testing.T) {
	hist := &svcHistogram{}
	hist.buckets.Add([]float64{10, 50}, []uint64{1, 2, 7})
	_, _, _, _, buckets := histToLatency(hist)
	last := buckets[len(buckets)-1]
	if len(buckets) != 3 || !last.Inf || last.LE != 50 || last.Count != 7 || buckets[0].Inf {
		t.Errorf("%+v", buckets)
	}
}
