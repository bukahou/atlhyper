package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 首页与提问页推荐的问题、以及常问的几类问题：每道题要用到的事实，工具都给得出，且与页面取的是同一个值
// （夹具里「页面」那一份就是页面接口用的同一个函数的返回，工具读的也是它）。题目与标准答案的出处见批次回报。

func askTool(t *testing.T, f *questionFixture, name, params string, allow func(string) bool) map[string]any {
	t.Helper()
	out, err := execTool(context.Background(), f.registry(), "c1", allow, name, params)
	if err != nil {
		t.Fatalf("%s %s：%v", name, params, err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%s 的结果不是 JSON：%v：%s", name, err, out)
	}
	return got
}

func pathOf(v any, keys ...any) any {
	for _, k := range keys {
		switch key := k.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[key]
		case int:
			a, ok := v.([]any)
			if !ok || key >= len(a) {
				return nil
			}
			v = a[key]
		}
	}
	return v
}

// 第 1 题「本周错误预算还剩多少？」：目标、目标窗口、剩余预算与 SLO 页同一个数（按目标窗口，不随查看窗口变）
func TestQuestion1_ErrorBudgetThisWeek(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_slo", `{}`, allowAll)
	page := f.slo.Domains
	for i, d := range page {
		if pathOf(got, "domains", i, "domain") != d.Domain {
			t.Fatalf("第 %d 个入口：%v", i, pathOf(got, "domains", i))
		}
		if pathOf(got, "domains", i, "target", "availability") != d.Target.Availability ||
			pathOf(got, "domains", i, "target", "windowDays") != float64(d.Target.WindowDays) {
			t.Errorf("%s 的目标与页面不同：%v", d.Domain, pathOf(got, "domains", i, "target"))
		}
		if pathOf(got, "domains", i, "budget", "remainingPct") != *d.ErrorBudgetRemaining {
			t.Errorf("%s 的剩余预算与页面不同：%v，页面 %v", d.Domain, pathOf(got, "domains", i, "budget"), *d.ErrorBudgetRemaining)
		}
		if pathOf(got, "domains", i, "status") != d.Status {
			t.Errorf("%s 的达标与否与页面不同：%v", d.Domain, pathOf(got, "domains", i, "status"))
		}
	}
	if pathOf(got, "summary", "tightestBudget", "host") != page[0].Domain {
		t.Errorf("预算最紧的入口与页面不同：%v", pathOf(got, "summary"))
	}
}

// 第 2 题「某服务最近慢不慢、慢在哪」：P95（与目标同一个分位）、时间花在哪个下游、最慢的接口，与服务页同一份
func TestQuestion2_ServiceSlowWhere(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_service", `{"namespace":"shop","name":"gateway"}`, allowAll)
	page := f.service
	if pathOf(got, "p95Ms") != page.Service.P95Ms {
		t.Errorf("P95 与服务页不同：%v", got)
	}
	if pathOf(got, "callees", 0, "name") != page.Callees[0].Name || pathOf(got, "callees", 0, "timeSharePct") != page.Callees[0].TimeSharePct {
		t.Errorf("时间花在哪个下游与服务页不同：%v", pathOf(got, "callees"))
	}
	if pathOf(got, "operations", 0, "name") != page.Operations[0].Name {
		t.Errorf("最慢的接口与服务页不同：%v", pathOf(got, "operations"))
	}
	if pathOf(got, "workload", "name") != page.Workload.Name {
		t.Errorf("链路服务名对应的工作负载：%v", pathOf(got, "workload"))
	}
}

// 第 4 题「现在有几起进行中的事件？各是什么原因？」：按页面的阶段数（进行中 / 恢复观察），每起带事件自己的结论与把握、方案的结果，风险分是百分制
func TestQuestion4_IncidentsWithTheirConclusions(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "get_recent_incidents", `{}`, allowAll)
	if pathOf(got, "counts", "active") != float64(0) || pathOf(got, "counts", "recovering") != float64(len(f.incidents)) {
		t.Errorf("各阶段的个数：%v", pathOf(got, "counts"))
	}
	for i, inc := range f.incidents {
		if pathOf(got, "incidents", i, "id") != inc.ID || pathOf(got, "incidents", i, "phase") != "recovering" {
			t.Errorf("第 %d 起：%v", i, pathOf(got, "incidents", i))
		}
		if pathOf(got, "incidents", i, "peakRisk") != float64(90) {
			t.Errorf("风险分要是百分制：%v", pathOf(got, "incidents", i, "peakRisk"))
		}
		inv := f.investigations[inc.ID]
		if pathOf(got, "incidents", i, "conclusion", "rootCause") != inv.Findings.RootCause.Statement ||
			pathOf(got, "incidents", i, "conclusion", "confidencePct") != float64(80) {
			t.Errorf("第 %d 起没有带事件自己的结论：%v", i, pathOf(got, "incidents", i))
		}
	}
	if pathOf(got, "incidents", 0, "ownerStatus") != "plan_recovered" {
		t.Errorf("按方案恢复的事件要写出来：%v", pathOf(got, "incidents", 0))
	}
}

// 第 5 题「最近 24 小时最多的错误是哪一种？」：错误页同一份分组（种类、次数、状态码），不是去搜 ERROR 日志
func TestQuestion5_TopErrorGroup(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_errors", `{"action":"list","since":"24h"}`, allowAll)
	page := f.errors.Items
	for i := range page {
		if pathOf(got, "items", i, "fingerprint") != page[i].Fingerprint || pathOf(got, "items", i, "count") != float64(page[i].Count) ||
			pathOf(got, "items", i, "statusCode") != float64(page[i].StatusCode) {
			t.Errorf("第 %d 种与错误页不同：%v", i, pathOf(got, "items", i))
		}
	}
	if pathOf(got, "summary", "occurrences") != float64(f.errors.Summary.Occurrences) {
		t.Errorf("总次数：%v", pathOf(got, "summary"))
	}
}

// 第 6 题「哪个节点的磁盘最快满？还剩几天？」：容量页同一份预测（哪一项、几天、依据几天的数据）
func TestQuestion6_DiskFullSoonest(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_capacity", `{}`, allowAll)
	first := f.capacity.Summary.First
	if pathOf(got, "first", "key") != first.Key || pathOf(got, "first", "days") != first.Days {
		t.Errorf("最先满的一项与容量页不同：%v", pathOf(got, "first"))
	}
	if pathOf(got, "items", 0, "key") != first.Key || pathOf(got, "items", 0, "subject") != "node-1" || pathOf(got, "items", 0, "dataDays") != float64(12) {
		t.Errorf("最先满的排第一、写出依据：%v", pathOf(got, "items", 0))
	}
	if pathOf(got, "items", 2, "eta", "state") != "insufficient_data" {
		t.Errorf("数据不够的如实写不预测：%v", pathOf(got, "items", 2))
	}
}

// 「哪些容器被限流得最厉害？」：容量工具一次给全集群的排名与一直贴着内存上限的容器，名单命名空间里的去掉；还没算过时写明不知道
func TestQueryCapacity_ThrottledAndNearLimit(t *testing.T) {
	f := newQuestionFixture()
	f.throttled = model.ThrottledRanking{}
	if got := askTool(t, f, "query_capacity", `{}`, allowAll); pathOf(got, "throttled", "items") != nil || !strings.Contains(pathOf(got, "throttled", "note").(string), "还没算过") {
		t.Errorf("还没算过：%v", pathOf(got, "throttled"))
	}
	f.throttled = model.ThrottledRanking{ComputedAt: "2026-12-05T06:00:00Z", Total: 30}
	for i := range 25 {
		f.throttled.Items = append(f.throttled.Items, model.ThrottledContainer{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: fmt.Sprintf("app-%d", i)}, Container: "app", Limit: "200m", Pct: float64(60 - i), Minutes: 90, Pod: "p"})
	}
	f.capacity.NearLimit = model.CapacityNearLimit{Items: []aiops.MemoryNearLimit{{Type: "deployment", Namespace: "shop", Name: "cache", Container: "app", UsedPct: 97}}, Total: 1, Percent: 95, Hours: 3}
	got := askTool(t, f, "query_capacity", `{}`, allowAll)
	items, _ := pathOf(got, "throttled", "items").([]any)
	if len(items) != maxThrottledListed || pathOf(got, "throttled", "items", 0, "name") != "app-0" || pathOf(got, "throttled", "items", 0, "pct") != float64(60) || pathOf(got, "throttled", "total") != float64(30) {
		t.Errorf("排名：%d 个 %v", len(items), pathOf(got, "throttled", "items", 0))
	}
	if pathOf(got, "memoryNearLimit", "items", 0, "name") != "cache" || pathOf(got, "memoryNearLimit", "total") != float64(1) {
		t.Errorf("贴着上限的：%v", pathOf(got, "memoryNearLimit"))
	}
}

// 第 8 题「哪个节点最吃紧？」：节点的 CPU、内存、磁盘、温度与基础设施页同一份；概览不再给另一份节点用量
func TestQuestion8_TightestNode(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_nodes", `{}`, allowAll)
	if pathOf(got, "nodes", 0, "name") != "node-4" || pathOf(got, "nodes", 0, "memoryPct") != f.nodes[0].Memory.UsagePct {
		t.Errorf("内存用得最多的节点与基础设施页不同：%v", pathOf(got, "nodes", 0))
	}
	if pathOf(got, "nodes", 0, "primaryDisk", "usagePct") != f.nodes[0].Disks[0].UsagePct || pathOf(got, "nodes", 0, "cpuTempC") != f.nodes[0].Temperature.CPUTempC {
		t.Errorf("磁盘与温度：%v", pathOf(got, "nodes", 0))
	}
	overview, err := execTool(context.Background(), f.registry(), "c1", allowAll, "get_cluster_overview", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(overview, `"usage"`) || strings.Contains(overview, `"peakStats"`) {
		t.Errorf("概览不再给另一个出处的节点用量：%s", overview)
	}
}

// 「节点的网络断过没有」：网卡断开与节点页同一份；没有数据给 null，不给 0 次
func TestQueryNodes_NIC(t *testing.T) {
	f := newQuestionFixture()
	at := time.Date(2026, 12, 20, 0, 51, 0, 0, time.UTC)
	f.nodes[0].NIC = model.NodeNICView{State: model.NICDropped, Tone: model.ToneWarn, WindowHours: 24, Drops: 2,
		NICs: []model.NICView{{Name: "eno1", State: model.NICDropped, Drops: 2, LastDropAt: &at}}}
	f.nodes[1].NIC = model.NodeNICView{State: model.NICUnknown, Tone: model.ToneUnknown, NICs: []model.NICView{{Name: "eno1", State: model.NICUnknown}}}
	got := askTool(t, f, "query_nodes", `{}`, allowAll)
	if pathOf(got, "nodes", 0, "nic", "state") != "dropped" || pathOf(got, "nodes", 0, "nic", "drops") != float64(2) || pathOf(got, "nodes", 0, "nic", "windowHours") != float64(24) {
		t.Errorf("断过两次：%v", pathOf(got, "nodes", 0, "nic"))
	}
	if pathOf(got, "nodes", 0, "nic", "nics", 0, "name") != "eno1" || pathOf(got, "nodes", 0, "nic", "nics", 0, "lastDropAt") == nil {
		t.Errorf("哪块、最近一次：%v", pathOf(got, "nodes", 0, "nic", "nics"))
	}
	if pathOf(got, "nodes", 1, "nic", "state") != "unknown" || pathOf(got, "nodes", 1, "nic", "drops") != nil || pathOf(got, "nodes", 1, "nic", "nics", 0, "drops") != nil {
		t.Errorf("没有数据是不知道，不给 0：%v", pathOf(got, "nodes", 1, "nic"))
	}
}

// 条件开的事件：峰值风险是按严重度换算的常数，不给模型当风险，写明风险的来历
func TestIncidentRow_SeverityBasedRisk(t *testing.T) {
	f := newQuestionFixture()
	f.incidents[1].Source = database.IncidentSourceCondition
	got := askTool(t, f, "get_recent_incidents", `{}`, allowAll)
	if pathOf(got, "incidents", 1, "peakRisk") != nil || pathOf(got, "incidents", 1, "riskBasis") != aiops.RiskBasisSeverity {
		t.Errorf("条件事件不给峰值风险：%v", pathOf(got, "incidents", 1))
	}
	if pathOf(got, "incidents", 0, "peakRisk") != float64(90) || pathOf(got, "incidents", 0, "riskBasis") != aiops.RiskBasisEngine {
		t.Errorf("系统发现的照常给：%v", pathOf(got, "incidents", 0))
	}
}
