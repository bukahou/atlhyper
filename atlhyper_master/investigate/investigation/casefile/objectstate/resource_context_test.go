package objectstate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

var resRound = time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)

// fakePodSeries 按 Pod 名回曲线；err 不为空时一律失败
type fakePodSeries struct {
	views map[string]*model.PodSeriesView
	err   error
	asked []string
}

func (f *fakePodSeries) PodSeries(_ context.Context, _, ns, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	f.asked = append(f.asked, ns+"/"+pod+":"+metric)
	if f.err != nil {
		return nil, f.err
	}
	if v := f.views[pod]; v != nil {
		return v, nil
	}
	return &model.PodSeriesView{Metric: metric, Unit: model.PodUnitBytes, Points: []model.PodSeriesPoint{}}, nil
}

func cachePod(name, node string, restarts int32, lastReason string) cluster.Pod {
	p := casefiletest.PodWith("shop", name, cluster.PodContainerDetail{Name: "cache", State: "running", RestartCount: restarts,
		LastTerminationReason: lastReason, LastTerminationTime: resRound.Add(-5 * time.Minute).Format(time.RFC3339)})
	if lastReason == "" {
		p.Containers[0].LastTerminationTime = ""
	}
	p.Summary.NodeName = node
	return p
}

// 节点 n1 在这一轮起点前 30 分钟到后 10 分钟，可用内存从 30% 一路降到 5%，CPU 平稳
func resourceSnapshot() *cluster.ClusterSnapshot {
	var pts []cluster.NodeMetricsPoint
	for i := 0; i <= 40; i++ {
		at := resRound.Add(-30*time.Minute + time.Duration(i)*time.Minute)
		pts = append(pts, cluster.NodeMetricsPoint{Timestamp: at, MemPct: 70 + float64(i)*25/40, CPUPct: 20})
	}
	return &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{cachePod("cache-0", "n1", 1, "OOMKilled")},
		OTel: &cluster.OTelSnapshot{
			NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{{NodeName: "n1", Points: pts}},
			MetricsNodes:      []metrics.NodeMetrics{{NodeName: "n1", Memory: metrics.NodeMemory{TotalBytes: 8 << 30}}},
		},
	}
}

func podEntities(names ...string) []*database.AIOpsIncidentEntity {
	var out []*database.AIOpsIncidentEntity
	for i, n := range names {
		role := "affected"
		if i == 0 {
			role = "root_cause"
		}
		out = append(out, &database.AIOpsIncidentEntity{EntityKey: "shop/pod/" + n, Role: role})
	}
	return out
}

// 节点资源一节：后端算好起止、最低 / 最高、走势，模型直接引用
func TestNodeResources_WithData(t *testing.T) {
	ev := gatherResources(context.Background(), resourceInput{
		entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute), snap: resourceSnapshot(),
		podSeries: &fakePodSeries{},
	})
	got := ev.RenderNodes(time.UTC)
	for _, want := range []string{
		"节点 n1（Pod shop/cache-0 在这台节点上）",
		"可用内存：起 30.0%（约 2.4 GiB）→ 止 5.0%（约 410 MiB）",
		"最低 5.0%", "最高 30.0%", "持续下降",
		"CPU 使用率：起 20.0% → 止 20.0%", "基本平稳",
		"41 点",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}

// 拿不到节点数据：写明拿不到，⛔ 省略不说
func TestNodeResources_Unavailable(t *testing.T) {
	snap := resourceSnapshot()
	snap.OTel.NodeMetricsSeries = nil
	ev := gatherResources(context.Background(), resourceInput{
		entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute), snap: snap, podSeries: &fakePodSeries{},
	})
	if got := ev.RenderNodes(time.UTC); !strings.Contains(got, "节点 n1") || !strings.Contains(got, "这台节点这段时间的资源数据拿不到") {
		t.Errorf("没有节点序列：\n%s", got)
	}

	// 窗口早于快照保留的那一段
	late := gatherResources(context.Background(), resourceInput{
		entities: podEntities("cache-0"), round: resRound.Add(-5 * time.Hour), now: resRound.Add(10 * time.Minute), snap: resourceSnapshot(), podSeries: &fakePodSeries{},
	})
	if got := late.RenderNodes(time.UTC); !strings.Contains(got, "这台节点这段时间的资源数据拿不到") {
		t.Errorf("窗口已不在快照里：\n%s", got)
	}

	// Pod 不在快照里：认不出节点，也写明
	gone := gatherResources(context.Background(), resourceInput{
		entities: podEntities("cache-9"), round: resRound, now: resRound.Add(10 * time.Minute), snap: resourceSnapshot(), podSeries: &fakePodSeries{},
	})
	if got := gone.RenderNodes(time.UTC); !strings.Contains(got, "这台节点这段时间的资源数据拿不到") {
		t.Errorf("认不出节点：\n%s", got)
	}
}

// Pod 自己的内存曲线：没采到写明「没有内存曲线（没采到）」；读失败写明失败；有数据给起止与占上限
func TestPodMemory(t *testing.T) {
	in := resourceInput{entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute), snap: resourceSnapshot()}

	in.podSeries = &fakePodSeries{}
	if got := gatherResources(context.Background(), in).RenderNodes(time.UTC); !strings.Contains(got, "Pod shop/cache-0：这个 Pod 没有内存曲线（没采到）") {
		t.Errorf("没采到：\n%s", got)
	}

	in.podSeries = &fakePodSeries{err: errors.New("agent timeout")}
	if got := gatherResources(context.Background(), in).RenderNodes(time.UTC); !strings.Contains(got, "读这个 Pod 的内存曲线失败") {
		t.Errorf("读失败：\n%s", got)
	}

	limit := float64(8 << 30)
	ratio := func(v float64) *float64 { return &v }
	in.podSeries = &fakePodSeries{views: map[string]*model.PodSeriesView{"cache-0": {Unit: model.PodUnitBytes, Limit: &limit, Points: []model.PodSeriesPoint{
		{At: resRound.Add(-20 * time.Minute).Format(time.RFC3339), Value: 4 << 30, Max: 4 << 30, MaxLimitRatio: ratio(50)},
		{At: resRound.Add(-1 * time.Minute).Format(time.RFC3339), Value: 7.9 * (1 << 30), Max: 7.9 * (1 << 30), MaxLimitRatio: ratio(98.8)},
	}}}}
	got := gatherResources(context.Background(), in).RenderNodes(time.UTC)
	for _, want := range []string{"Pod shop/cache-0：内存起 4.0 GiB → 止 7.9 GiB", "上限 8.0 GiB", "最高占上限 98.8%"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}

// 同命名空间、同容器名的其他 Pod：重启、被结束的原因、有没有开事件；不超过 10 个，其余写个数
func TestPeerPods(t *testing.T) {
	snap := resourceSnapshot()
	for i := 1; i <= 12; i++ {
		reason, restarts := "", int32(0)
		if i <= 2 {
			reason, restarts = "OOMKilled", 1
		}
		snap.Pods = append(snap.Pods, cachePod(fmt.Sprintf("cache-%d", i), fmt.Sprintf("n%d", i%3+1), restarts, reason))
	}
	other := casefiletest.PodWith("other", "cache-x", cluster.PodContainerDetail{Name: "cache"})
	diff := casefiletest.PodWith("shop", "web-1", cluster.PodContainerDetail{Name: "web", RestartCount: 3, LastTerminationReason: "OOMKilled"})
	snap.Pods = append(snap.Pods, other, diff)

	ev := gatherResources(context.Background(), resourceInput{
		entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute), snap: snap, podSeries: &fakePodSeries{},
		incidents: []*database.AIOpsIncident{{ID: "inc-2", RootCause: "shop/pod/cache-1", CreatedAt: resRound.Add(8 * time.Minute)}},
	})
	got := ev.RenderPeers(time.UTC)
	for _, want := range []string{
		"同一个容器名 cache", "共 12 个", "列出 10 个",
		"Pod shop/cache-1", "上次被结束：OOMKilled", "有事件 inc-2", "Pod shop/cache-2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	for _, bad := range []string{"other/cache-x", "web-1", "Pod shop/cache-0（"} {
		if strings.Contains(got, bad) {
			t.Errorf("不该列 %q：\n%s", bad, got)
		}
	}
	if n := strings.Count(got, "\n- "); n != 10 {
		t.Errorf("最多 10 个，实际 %d：\n%s", n, got)
	}
	// 有重启或被结束过的在前
	if strings.Index(got, "cache-1（") > strings.Index(got, "cache-3（") || strings.Index(got, "cache-2（") > strings.Index(got, "cache-3（") {
		t.Errorf("出过事的在前：\n%s", got)
	}
}

// 同类 Pod 重启 0 次、没有上一次结束的记录：只说这个实例上没有（⛔ 不写成没有被结束过），给创建时刻；
// 创建晚于这一轮起点（被删掉重建过）时写明之前实例的结束记录看不到。阳性对照：被结束过的照常写原因与时刻
func TestPeerPods_NoTerminationRecord(t *testing.T) {
	snap := resourceSnapshot()
	rebuilt := cachePod("cache-1", "n2", 0, "")
	rebuilt.Summary.CreatedAt = resRound.Add(3 * time.Minute)
	steady := cachePod("cache-2", "n3", 0, "")
	steady.Summary.CreatedAt = resRound.Add(-24 * time.Hour)
	killed := cachePod("cache-3", "n1", 2, "OOMKilled")
	snap.Pods = append(snap.Pods, rebuilt, steady, killed)
	ev := gatherResources(context.Background(), resourceInput{entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute), snap: snap, podSeries: &fakePodSeries{}})
	got := ev.RenderPeers(time.UTC)
	line := func(name string) string {
		for _, l := range strings.Split(got, "\n") {
			if strings.HasPrefix(l, "- Pod shop/"+name+"（") {
				return l
			}
		}
		t.Fatalf("没有 %s 这一行：\n%s", name, got)
		return ""
	}
	r := line("cache-1")
	for _, want := range []string{"重启 0 次", "没有上一次结束的记录（只说明这个 Pod 实例上没有", "Pod 创建于 2026-12-08T02:03:00+00:00", "晚于这一轮起点", "之前实例的结束记录在这里看不到"} {
		if !strings.Contains(r, want) {
			t.Errorf("重建过的同类 Pod 缺 %q：\n%s", want, r)
		}
	}
	if s := line("cache-2"); !strings.Contains(s, "Pod 创建于 2026-12-07T02:00:00+00:00") || strings.Contains(s, "重建") {
		t.Errorf("创建早于这一轮起点的只写创建时刻：\n%s", s)
	}
	if k := line("cache-3"); !strings.Contains(k, "上次被结束：OOMKilled") || strings.Contains(k, "Pod 创建于") {
		t.Errorf("被结束过的照常写：\n%s", k)
	}
	if strings.Contains(got, "没有被结束过") {
		t.Errorf("不得写成没有被结束过：\n%s", got)
	}
}

// 做法要求写在消息里（⛔ 系统提示词，它逐字不变）：排除某一层之前先看节点走势与同类对象
func TestResourceSections_InMessageNotSystem(t *testing.T) {
	pc := &prompts.IncidentPromptContext{NodeResources: "节点 n1：…", PeerPods: "共 1 个：…"}
	user := prompts.BuildAnalysisUserPrompt(pc)
	for _, want := range []string{"## 节点这段时间的资源", "## 同命名空间同类的其他 Pod", "原因未确定", "节点的资源走势"} {
		if !strings.Contains(user, want) {
			t.Errorf("消息里缺 %q：\n%s", want, user)
		}
	}
	if sys := prompts.BuildAnalysisPrompt(8, "submit_report", prompts.CodeReading{}, nil); strings.Contains(sys, "节点的资源走势") {
		t.Error("做法要求不进系统提示词")
	}
	bg := prompts.BuildBackgroundPrompt(pc)
	if !strings.Contains(bg.User, "节点的资源走势") || strings.Contains(bg.System, "节点的资源走势") {
		t.Error("后台分析同样写在消息里")
	}
}

// A2：相似历史事件按根因实体查询，必须排除当前事件本身（曾把自己当成「相同 ID 的历史事件」）
func TestExcludeIncident(t *testing.T) {
	list := []*database.AIOpsIncident{{ID: "inc-cur"}, {ID: "inc-old-001"}, {ID: "inc-old-002"}}
	got := ExcludeIncident(list, "inc-cur")
	if len(got) != 2 || got[0].ID != "inc-old-001" || got[1].ID != "inc-old-002" {
		t.Errorf("got %+v", got)
	}
	if got := ExcludeIncident(nil, "x"); len(got) != 0 {
		t.Errorf("nil → 空，得到 %+v", got)
	}
}
