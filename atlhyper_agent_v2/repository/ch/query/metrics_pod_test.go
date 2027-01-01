package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/common/metricnames"
	"AtlHyper/model_v3/metrics"
)

var podT0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

// dev 与 prod 共用 ClickHouse：带时间窗与 LIMIT，指标名只用 kubelet 统计清单里的，值都走参数
func TestPodSeriesQuery_OnePod(t *testing.T) {
	q, args, err := podSeriesQuery(podSeriesFilter{namespace: "shop", pod: "checkout-7d9f8c-abcde", metric: metrics.PodMetricMemory,
		start: podT0, end: podT0.Add(time.Hour), step: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{"FROM otel_metrics_gauge", "MetricName = ?", "TimeUnix >= ?", "TimeUnix < ?", "INTERVAL 60 SECOND", "LIMIT ",
		"ResourceAttributes['" + metricnames.KubeletAttrNamespace + "'] = ?", "ResourceAttributes['" + metricnames.KubeletAttrPod + "'] = ?"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺 %q：\n%s", must, q)
		}
	}
	if strings.Contains(q, "checkout") || strings.Contains(q, "shop") {
		t.Errorf("名字不能拼进 SQL：\n%s", q)
	}
	if args[0] != metricnames.KubeletPodMemory || args[1] != "shop" || args[4] != "checkout-7d9f8c-abcde" {
		t.Errorf("参数：指标统一名换成原名、命名空间、起止、Pod：%v", args)
	}
}

func TestPodSeriesQuery_Workload(t *testing.T) {
	owners := []metrics.PodOwner{{Name: "checkout-7d9f8c"}, {Name: "db", Ordinal: true}}
	q, args, err := podSeriesQuery(podSeriesFilter{namespace: "shop", owners: owners, metric: metrics.PodMetricCPU,
		start: podT0, end: podT0.Add(time.Hour), step: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(q, "startsWith(") != 2 || strings.Count(q, "match(") != 2 || !strings.Contains(q, " OR ") {
		t.Errorf("每个控制器一组「前缀 + 后缀写法」，之间是或：\n%s", q)
	}
	if args[0] != metricnames.KubeletPodCPU {
		t.Errorf("CPU 用 %s：%v", metricnames.KubeletPodCPU, args[0])
	}
	// 前缀、后缀起点（ClickHouse 的 substring 从 1 数）、后缀写法
	rest := args[4:]
	if rest[0] != "checkout-7d9f8c-" || rest[1] != len("checkout-7d9f8c-")+1 || rest[2] != podSuffixRandom ||
		rest[3] != "db-" || rest[4] != len("db-")+1 || rest[5] != podSuffixOrdinal {
		t.Errorf("控制器的参数：%v", rest)
	}
}

func TestPodSeriesQuery_Rejects(t *testing.T) {
	base := podSeriesFilter{namespace: "shop", pod: "p", metric: metrics.PodMetricCPU, start: podT0, end: podT0.Add(time.Hour), step: time.Minute}
	bad := []podSeriesFilter{
		{namespace: "shop", metric: metrics.PodMetricCPU, start: base.start, end: base.end, step: base.step}, // 没有 Pod 也没有控制器
		func() podSeriesFilter { f := base; f.metric = "disk"; return f }(),
		func() podSeriesFilter { f := base; f.step = 0; return f }(),
	}
	for i, f := range bad {
		if _, _, err := podSeriesQuery(f); err == nil {
			t.Errorf("第 %d 个应拒绝：%+v", i, f)
		}
	}
}

// 后缀写法：随机串只认 5 位小写字母数字，序号只认数字（同名前缀的别的工作负载不混进来）
func TestPodSuffixPatterns(t *testing.T) {
	if podSuffixPattern(metrics.PodOwner{Ordinal: true}) != podSuffixOrdinal || podSuffixPattern(metrics.PodOwner{}) != podSuffixRandom {
		t.Error("StatefulSet 用序号，其余用随机串")
	}
	if podSuffixOrdinal != "^[0-9]+$" || podSuffixRandom != "^[a-z0-9]{5}$" {
		t.Errorf("写法：%q %q", podSuffixOrdinal, podSuffixRandom)
	}
}

func TestBuildPodSeries(t *testing.T) {
	rows := []podSeriesRow{
		{bucket: podT0, avg: 100, max: 150, pods: 2, lastAt: podT0.Add(50 * time.Second)},
		{bucket: podT0.Add(time.Minute), avg: 120, max: 120, pods: 1, lastAt: podT0.Add(110 * time.Second)},
	}
	out := buildPodSeries(metrics.PodMetricMemory, time.Minute, rows)
	if out.Metric != metrics.PodMetricMemory || out.StepSeconds != 60 || len(out.Points) != 2 {
		t.Fatalf("%+v", out)
	}
	p := out.Points[0]
	if p.At != "2026-12-01T03:00:00Z" || p.Avg != 100 || p.Max != 150 || p.Pods != 2 {
		t.Errorf("第一格：%+v", p)
	}
	if out.LastAt != "2026-12-01T03:01:50Z" {
		t.Errorf("最后一个原始点：%q", out.LastAt)
	}
	if empty := buildPodSeries(metrics.PodMetricCPU, time.Minute, nil); empty.Points == nil || len(empty.Points) != 0 || empty.LastAt != "" {
		t.Errorf("没有数据：空数组、没有最后时间：%+v", empty)
	}
}

// 自检要覆盖 Pod 一级的两个指标（采集断了在「数据有多新」里看得到）
func TestKubeletStatsMetrics_IncludePodMetrics(t *testing.T) {
	q := kubeletStatsCollectedQuery()
	for _, m := range []string{metricnames.KubeletPodCPU, metricnames.KubeletPodMemory} {
		if !strings.Contains(q, "'"+m+"'") {
			t.Errorf("自检漏了 %s", m)
		}
	}
	for _, m := range metrics.PodMetrics {
		if podMetricNames[m] == "" {
			t.Errorf("%s 没有对应的原名", m)
		}
	}
}
