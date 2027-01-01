package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// execToolWith 同 execTool，交回这次调用的 Invocation（看收窄的计数）
func execToolWith(reg *toolkit.Registry, name, params string) (string, *toolkit.Invocation, error) {
	t, _ := reg.Lookup(name)
	inv := testInvocation()
	inv.Allow, inv.Ceiling = allowAll, toolkit.S1Content
	out, err := t.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allowAll, []byte(params))
	return out, inv, err
}

const rawPodWithExtras = `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web-1","namespace":"shop",
 "annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{}"}},
 "status":{"containerStatuses":[{"name":"web","lastState":{"terminated":{"exitCode":137,"reason":"OOMKilled","message":"tail xxxxxxxx"}}}]}}`

// Master 对 Agent 的结果再收窄一次（同一个函数）：旧 Agent 没收窄的由这里兜住、计数照记；新 Agent 收窄过的再过一遍不变、计数取 Agent 报的（不重复算）
func TestReNarrowIsIdempotent(t *testing.T) {
	narrowed, n, err := command.NarrowObjectForAI([]byte(rawPodWithExtras))
	if err != nil || n != 2 {
		t.Fatal(err, n)
	}
	cases := map[string]*command.Result{
		"旧 Agent（没收窄、不报计数）": {Success: true, Output: rawPodWithExtras},
		"新 Agent（已收窄、报了计数）": {Success: true, Output: string(narrowed), Narrowed: &command.Narrowing{Fields: 2}},
	}
	var outs []string
	for name, res := range cases {
		runner := &recordingRunner{result: res}
		out, inv, err := execToolWith(clusterRegistry(runner), "query_cluster", `{"action":"get","kind":"Pod","namespace":"shop","name":"web-1"}`)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if strings.Contains(out, "xxxxxxxx") || strings.Contains(out, "last-applied") || !strings.Contains(out, "OOMKilled") {
			t.Errorf("%s：交给模型的：%s", name, out)
		}
		if got := inv.Narrowed(); got != (command.Narrowing{Fields: 2}) {
			t.Errorf("%s：计数 %+v，应为 Fields 2", name, got)
		}
		outs = append(outs, out)
	}
	var a, b any
	_ = json.Unmarshal([]byte(outs[0]), &a)
	_ = json.Unmarshal([]byte(outs[1]), &b)
	if !jsonEqual(a, b) {
		t.Errorf("两种 Agent 交给模型的不一样：\n%s\n%s", outs[0], outs[1])
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// 日志：旧 Agent 的结果由 Master 按名单收窄（每条带去掉的个数、交给模型的没有名单外的值）；新 Agent 的计数照取
func TestQueryLogsReNarrowedForOldAgent(t *testing.T) {
	raw, _ := json.Marshal(logmodel.QueryResult{Total: 1, Logs: []logmodel.Entry{{ServiceName: "checkout", Body: "payment failed",
		Attributes: map[string]string{"http.route": "/pay", "user.email": "a@example.com", "url.full": "https://api.example.com/?card=0000"}}}})
	runner := &recordingRunner{result: &command.Result{Success: true, Output: string(raw)}}
	reg := toolkit.NewRegistry()
	reg.Register(observeTools(Deps{Commands: runner, ToolTimeout: time.Second})...)
	out, inv, err := execToolWith(reg, "query_logs", `{"service":"checkout"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "a@example.com") || strings.Contains(out, "card=0000") || !strings.Contains(out, `"droppedAttributes":2`) || !strings.Contains(out, "/pay") {
		t.Errorf("交给模型的：%s", out)
	}
	if inv.Narrowed().Attributes != 2 {
		t.Errorf("计数 %+v", inv.Narrowed())
	}
	// 新 Agent：已收窄、报了 2 个
	var res logmodel.QueryResult
	_ = json.Unmarshal(raw, &res)
	ai, _ := command.NarrowLogsForAI(&res)
	narrowed, _ := json.Marshal(ai)
	runner.result = &command.Result{Success: true, Output: string(narrowed), Narrowed: &command.Narrowing{Attributes: 2}}
	out2, inv2, err := execToolWith(reg, "query_logs", `{"service":"checkout"}`)
	if err != nil || out2 != out || inv2.Narrowed().Attributes != 2 {
		t.Errorf("新 Agent：%v %+v\n%s\n%s", err, inv2.Narrowed(), out, out2)
	}
	// 收窄不了（不是日志结果的 JSON）就报错，⛔ 原样交出
	runner.result = &command.Result{Success: true, Output: "not json"}
	if _, _, err := execToolWith(reg, "query_logs", `{}`); err == nil {
		t.Error("解析不了应报错")
	}
}

// 不带命名空间的 get_events：旧 Agent 给的系统命名空间的行由 Master 去掉
func TestGetEventsReNarrowedForOldAgent(t *testing.T) {
	events := `{"kind":"EventList","items":[{"metadata":{"name":"e1","namespace":"kube-system"},"reason":"Pulled"},{"metadata":{"name":"e2","namespace":"shop"},"reason":"BackOff"}]}`
	runner := &recordingRunner{result: &command.Result{Success: true, Output: events}}
	out, inv, err := execToolWith(clusterRegistry(runner), "query_cluster", `{"action":"get_events","kind":"Event"}`)
	if err != nil || strings.Contains(out, "Pulled") || !strings.Contains(out, "BackOff") || inv.Narrowed().Rows != 1 {
		t.Errorf("%v %+v %s", err, inv.Narrowed(), out)
	}
}

// 资源类型的枚举就是共用的名单（Agent 那边的类型表由 Agent 的测试核对同一份）
func TestKindsMatchAgent(t *testing.T) {
	def := queryClusterTool(Deps{}).Definition()
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(def.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Properties["kind"].Enum, command.AIReadableKinds) {
		t.Errorf("kind 枚举 %v，名单 %v", schema.Properties["kind"].Enum, command.AIReadableKinds)
	}
}

// 持久化的事件：显式指定系统命名空间拒绝；按集群查时系统命名空间的行不给，计数照记
func TestEventHistoryHidesSystemNamespaces(t *testing.T) {
	now := time.Now().UTC()
	log := &fakeEventLog{byCluster: []*database.ClusterEvent{
		{InvolvedKind: "Pod", InvolvedNamespace: "kube-system", InvolvedName: "coredns", Reason: "BackOff", LastTimestamp: now},
		{InvolvedKind: "Pod", InvolvedNamespace: "shop", InvolvedName: "web-1", Reason: "BackOff", LastTimestamp: now},
	}}
	reg := toolkit.NewRegistry()
	reg.Register(eventHistoryTool(log, nil))
	out, inv, err := execToolWith(reg, "get_event_history", `{}`)
	if err != nil || strings.Contains(out, "coredns") || !strings.Contains(out, "web-1") || inv.Narrowed().Rows != 1 {
		t.Errorf("%v %+v %s", err, inv.Narrowed(), out)
	}
	if _, _, err := execToolWith(reg, "get_event_history", `{"namespace":"kube-system"}`); err == nil {
		t.Error("显式指定系统命名空间应拒绝")
	}
}

// 说明里写明系统命名空间不在可查范围（从共用名单渲染）、日志属性只留结构字段与 droppedAttributes 的意思
func TestDescriptionsNameScope(t *testing.T) {
	desc := queryClusterTool(Deps{}).Description()
	for _, ns := range command.AISystemNamespaces {
		if !strings.Contains(desc, ns) {
			t.Errorf("query_cluster 的说明里没有 %s", ns)
		}
	}
	for _, tool := range observeTools(Deps{}) {
		if tool.Name() == "query_logs" && !strings.Contains(tool.Description(), "droppedAttributes") {
			t.Errorf("query_logs 的说明没讲 droppedAttributes：%s", tool.Description())
		}
	}
}
