package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// workloadAgent 按指令给 Agent 真实会给的形状：工作负载的原始对象、容器日志（上一次运行 / 现在运行的）
type workloadAgent struct {
	mu   sync.Mutex
	reqs []*model.CreateCommandRequest
	// logErr 读日志失败
	logErr string
}

func (a *workloadAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	a.mu.Lock()
	a.reqs = append(a.reqs, req)
	a.mu.Unlock()
	if req.Action == command.ActionGetLogs {
		if a.logErr != "" {
			return &command.Result{Success: false, Error: a.logErr}, nil
		}
		run := "现在这次"
		if prev, _ := req.Params["previous"].(bool); prev {
			run = "上一次"
		}
		return &command.Result{Success: true, Output: fmt.Sprintf("%s %s 开始\nfatal: %s日志正文", req.TargetName, req.Params["container"], run)}, nil
	}
	if req.TargetName != "checkout" && req.TargetName != "cache" {
		return &command.Result{Success: false, Code: command.CodeNotFound, Error: "not found"}, nil
	}
	return &command.Result{Success: true, Output: `{"apiVersion":"apps/v1","kind":"` + req.TargetKind + `","metadata":{"name":"` + req.TargetName + `","namespace":"shop"},"spec":{"replicas":7},"status":{"readyReplicas":5}}`}, nil
}

func (a *workloadAgent) logRequests() []*model.CreateCommandRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*model.CreateCommandRequest
	for _, r := range a.reqs {
		if r.Action == command.ActionGetLogs {
			out = append(out, r)
		}
	}
	return out
}

// restartingSnapshot Deployment shop/checkout 7 个 Pod：a 内存超限反复重启（12 次、10 分钟前）、b 起不来（探针失败、没就绪、没重启过）、
// c 三天前重启过、其余正常；探针在模板上；链路里叫 checkout-svc
func restartingSnapshot(now time.Time) *cluster.ClusterSnapshot {
	code := int32(137)
	pod := func(suffix string, ready bool, restarts int32, edit func(*cluster.PodContainerDetail)) cluster.Pod {
		c := cluster.PodContainerDetail{Name: "app", State: "running", Ready: ready, RestartCount: restarts,
			Limits: map[string]string{"memory": "256Mi"}}
		if edit != nil {
			edit(&c)
		}
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7c9-" + suffix, NodeName: "worker-1", OwnerKind: "ReplicaSet", OwnerName: "checkout-7c9",
			CreatedAt: now.Add(-5 * 24 * time.Hour)},
			Status: cluster.PodStatus{Phase: "Running", Restarts: restarts, Ready: map[bool]string{true: "1/1", false: "0/1"}[ready]}, Containers: []cluster.PodContainerDetail{c}}
	}
	pods := []cluster.Pod{
		pod("d", true, 0, nil), pod("e", true, 0, nil), pod("f", true, 0, nil), pod("g", true, 0, nil),
		pod("c", true, 1, func(c *cluster.PodContainerDetail) {
			c.LastTerminationReason, c.LastTerminationTime = "Error", now.Add(-72*time.Hour).Format(time.RFC3339)
		}),
		pod("b", false, 0, nil),
		pod("a", false, 12, func(c *cluster.PodContainerDetail) {
			c.State, c.StateReason = "waiting", "CrashLoopBackOff"
			c.LastTerminationReason, c.LastTerminationTime, c.LastTerminationExitCode = "OOMKilled", now.Add(-10*time.Minute).Format(time.RFC3339), &code
			c.LastTerminationMessage = "应用写的终止信息"
		}),
	}
	return &cluster.ClusterSnapshot{
		FetchedAt: now,
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}, Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{
			Name: "app", LivenessProbe: &cluster.Probe{Type: "httpGet", Path: "/healthz", Port: 8080, PeriodSeconds: 10, TimeoutSeconds: 1, FailureThreshold: 3}}}}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7c9", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods:        pods,
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout-svc", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "checkout"}}},
	}
}

func warningEvents(now time.Time) *fakeEventLog {
	row := func(kind, name, reason, msg string, count int32, ago time.Duration) *database.ClusterEvent {
		return &database.ClusterEvent{InvolvedKind: kind, InvolvedNamespace: "shop", InvolvedName: name, Reason: reason, Message: msg, Count: count,
			FirstTimestamp: now.Add(-ago - time.Hour), LastTimestamp: now.Add(-ago)}
	}
	return &fakeEventLog{byCluster: []*database.ClusterEvent{
		row("Pod", "checkout-7c9-a", "BackOff", "Back-off restarting failed container app in pod checkout-7c9-a", 40, 5*time.Minute),
		row("Pod", "checkout-7c9-b", "BackOff", "Back-off restarting failed container app in pod checkout-7c9-b", 2, 9*time.Minute),
		row("Pod", "checkout-7c9-gone", "Unhealthy", "Liveness probe failed: HTTP 500", 3, 2*time.Hour), // 已删掉的 Pod
		row("ReplicaSet", "checkout-7c9", "FailedCreate", "exceeded quota", 1, 3*time.Hour),
		row("Pod", "checkout-web-5f-x", "BackOff", "别的工作负载", 1, time.Minute), // 名字开头相同的另一个工作负载
		row("Pod", "cart-1", "BackOff", "别的工作负载", 1, time.Minute),
	}}
}

func workloadRegistry(agent *workloadAgent, now time.Time) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(queryClusterTool(Deps{Commands: agent, Snapshots: fakeSnaps{restartingSnapshot(now)}, Events: warningEvents(now), ToolTimeout: time.Second}))
	return reg
}

const describeCheckout = `{"action":"describe","kind":"Deployment","namespace":"shop","name":"checkout"}`

// 一次 describe 就能回答「它为什么老重启」：各 Pod 的状态与近 24 小时重启、上次终止的原因 / 退出码 / 时刻、探针、合并的 Warning 事件、终止前后的日志；
// 原来的对象字段一个不少（对外的契约只加不删）
func TestDescribeWorkload_AnswersWhyItRestarts(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	agent := &workloadAgent{}
	onChatAndMCP(t, workloadRegistry(agent, now), "query_cluster", describeCheckout, func(t *testing.T, got map[string]any) {
		for _, k := range []string{"apiVersion", "kind", "metadata", "spec", "status"} {
			if got[k] == nil {
				t.Errorf("原来的字段 %s 没了：%v", k, got)
			}
		}
		if pathOf(got, "pods", "total") != float64(7) || pathOf(got, "pods", "withProblems") != float64(2) {
			t.Errorf("个数：%v", pathOf(got, "pods"))
		}
		first := pathOf(got, "pods", "items", 0)
		if pathOf(first, "name") != "checkout-7c9-a" || pathOf(first, "containers", 0, "stateReason") != "CrashLoopBackOff" || pathOf(first, "restartsTotal") != float64(12) {
			t.Errorf("最有问题的排第一：%v", first)
		}
		last := pathOf(first, "containers", 0, "lastTermination")
		if pathOf(last, "reason") != "OOMKilled" || pathOf(last, "exitCode") != float64(137) || pathOf(last, "at") == nil {
			t.Errorf("上次终止：%v", last)
		}
		// 近 24 小时重启几次：K8s 只留累计与最后一次，说得清才给个数，说不清写至少几次
		if pathOf(first, "restarts24h", "count") != nil || pathOf(first, "restarts24h", "atLeast") != float64(1) {
			t.Errorf("近 24 小时重启：%v", pathOf(first, "restarts24h"))
		}
		if pathOf(got, "pods", "items", 1, "name") != "checkout-7c9-b" || pathOf(got, "pods", "items", 1, "restarts24h", "count") != float64(0) {
			t.Errorf("第二个是没就绪的：%v", pathOf(got, "pods", "items", 1))
		}
		if pathOf(got, "pods", "items", 2) != nil || pathOf(got, "pods", "notListed") != float64(5) {
			t.Errorf("Pod 多时其余正常的只给个数：%v", pathOf(got, "pods"))
		}
		if p, _ := pathOf(got, "pods", "probes", 0, "liveness").(string); !strings.Contains(p, "/healthz") || !strings.Contains(p, "8080") || !strings.Contains(p, "3 次") {
			t.Errorf("探针配置：%v", pathOf(got, "pods", "probes"))
		}
		// 事件按原因与同一类消息合并：两个 Pod 的 BackOff 是一条；已删掉的 Pod、ReplicaSet 的在内，别的工作负载的不在
		ev := pathOf(got, "warningEvents", "items")
		if pathOf(ev, 0, "reason") != "BackOff" || pathOf(ev, 0, "count") != float64(42) || pathOf(ev, 0, "objects") != float64(2) || pathOf(ev, 3) != nil {
			t.Errorf("合并后的事件：%v", ev)
		}
		lt := pathOf(got, "logTails", 0)
		prev, _ := pathOf(lt, "previousRun").(string)
		cur, _ := pathOf(lt, "currentRun").(string)
		if pathOf(lt, "pod") != "checkout-7c9-a" || pathOf(lt, "container") != "app" || !strings.Contains(prev, "上一次日志正文") || !strings.Contains(cur, "现在这次日志正文") {
			t.Errorf("终止前后的日志：%v", pathOf(got, "logTails"))
		}
		if pathOf(got, "logTails", 1) != nil {
			t.Errorf("近 24 小时没重启过的不读日志：%v", pathOf(got, "logTails"))
		}
	})
	for _, r := range agent.logRequests() {
		if r.Source != command.SourceAI || r.UserID == 0 {
			t.Errorf("读日志的指令要带下发者：%+v", r)
		}
	}
}

// 应用写在终止信息里的文字照旧不交给 AI
func TestDescribeWorkload_NoTerminationMessage(t *testing.T) {
	out, _, err := execToolWith(workloadRegistry(&workloadAgent{}, time.Now().UTC()), "query_cluster", describeCheckout)
	if err != nil || strings.Contains(out, "应用写的终止信息") {
		t.Errorf("%v\n%s", err, out)
	}
}

// 没有读 Pod 日志的权限：不下发读日志的指令、不给正文、写明没有权限（不是没有日志）；没有读事件的权限同理
func TestDescribeWorkload_PermissionsPerPart(t *testing.T) {
	now := time.Now().UTC()
	agent := &workloadAgent{}
	allow := func(p string) bool { return p != toolkit.PermPodLogsRead && p != toolkit.PermEventsRead }
	out, err := execTool(context.Background(), workloadRegistry(agent, now), "c1", allow, "query_cluster", describeCheckout)
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.logRequests()) != 0 || strings.Contains(out, "日志正文") || !strings.Contains(out, `"logTailsHidden":true`) || !strings.Contains(out, `"warningEventsHidden":true`) || strings.Contains(out, "BackOff restarting") {
		t.Errorf("没有权限时：%s", out)
	}
}

// 日志按「容器日志」的留存规则：交给模型的有正文，库里存的（对话与调查步骤）没有，读回时看得出没存；审计记下这次带了容器日志
func TestDescribeWorkload_LogsNotStored(t *testing.T) {
	now := time.Now().UTC()
	audit := &auditRows{}
	b, err := toolbase.NewToolBase(workloadRegistry(&workloadAgent{}, now), audit, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, caller := range everyChannel() {
		res, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_cluster", Params: describeCheckout})
		if err != nil {
			t.Fatal(caller.Channel, err)
		}
		if !strings.Contains(res.ForModel, "日志正文") {
			t.Errorf("%s：交给模型的要有日志：%s", caller.Channel, res.ForModel)
		}
		stored := res.Stored(now)
		if strings.Contains(stored.Content, "日志正文") {
			t.Errorf("%s：库里不该有日志正文：%s", caller.Channel, stored.Content)
		}
		if caller.Channel != toolbase.ChannelMCP && (!strings.Contains(stored.Content, "OOMKilled") || !strings.Contains(stored.Content, "不保存")) {
			t.Errorf("%s：其余部分照存、写明日志没存：%+v", caller.Channel, stored)
		}
		if row := audit.rows[len(audit.rows)-1]; !strings.Contains(row.RequestBody, toolkit.LabelContainerLogs) {
			t.Errorf("%s：审计要记下带了容器日志：%s", caller.Channel, row.RequestBody)
		}
	}
}

// 日志读不到：写明读不到，不影响其余；快照读不到：仍给对象，写明 Pod 看不到（不是没有 Pod）
func TestDescribeWorkload_PartialFailures(t *testing.T) {
	now := time.Now().UTC()
	out, err := execTool(context.Background(), workloadRegistry(&workloadAgent{logErr: "container gone"}, now), "c1", allowAll, "query_cluster", describeCheckout)
	if err != nil || !strings.Contains(out, "没读到") || !strings.Contains(out, "OOMKilled") {
		t.Errorf("日志读不到：%v %s", err, out)
	}
	reg := toolkit.NewRegistry()
	reg.Register(queryClusterTool(Deps{Commands: &workloadAgent{}, Snapshots: fakeSnaps{}, ToolTimeout: time.Second}))
	out, err = execTool(context.Background(), reg, "c1", allowAll, "query_cluster", describeCheckout)
	if err != nil || !strings.Contains(out, `"readyReplicas":5`) || !strings.Contains(out, `"podsStatus":"unavailable"`) {
		t.Errorf("没有快照：%v %s", err, out)
	}
	stale := restartingSnapshot(now)
	stale.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindPods}}
	reg = toolkit.NewRegistry()
	reg.Register(queryClusterTool(Deps{Commands: &workloadAgent{}, Snapshots: fakeSnaps{stale}, ToolTimeout: time.Second}))
	if out, err = execTool(context.Background(), reg, "c1", allowAll, "query_cluster", describeCheckout); err != nil || !strings.Contains(out, "这一轮没采到 Pod") {
		t.Errorf("Pod 这一轮没采到：%v %s", err, out)
	}
}

// 用链路里的服务名查：认到 Deployment 再查，写明是按哪个名字认的；认不到时退回查不到、给最像的
func TestDescribeWorkload_ByServiceName(t *testing.T) {
	now := time.Now().UTC()
	agent := &workloadAgent{}
	out, err := execTool(context.Background(), workloadRegistry(agent, now), "c1", allowAll, "query_cluster", `{"action":"describe","kind":"Deployment","namespace":"shop","name":"checkout-svc"}`)
	if err != nil || !strings.Contains(out, "链路里的服务名") || !strings.Contains(out, "OOMKilled") {
		t.Errorf("服务名：%v %s", err, out)
	}
	_, err = execTool(context.Background(), workloadRegistry(agent, now), "c1", allowAll, "query_cluster", `{"action":"describe","kind":"Deployment","namespace":"shop","name":"chekout"}`)
	if !errors.Is(err, toolkit.ErrNotFound) || !strings.Contains(err.Error(), "Deployment shop/checkout") {
		t.Errorf("写错的名字：%v", err)
	}
}

// 都正常、Pod 不多：全列；创建不到 24 小时的重启次数就是近 24 小时的次数
func TestRestarts24h(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	pod := func(created time.Duration, restarts int32, lastAgo time.Duration) *cluster.Pod {
		c := cluster.PodContainerDetail{Name: "app", RestartCount: restarts}
		if lastAgo > 0 {
			c.LastTerminationReason, c.LastTerminationTime = "Error", now.Add(-lastAgo).Format(time.RFC3339)
		}
		return &cluster.Pod{Summary: cluster.PodSummary{CreatedAt: now.Add(-created)}, Status: cluster.PodStatus{Restarts: restarts}, Containers: []cluster.PodContainerDetail{c}}
	}
	n := func(v int) *int { return &v }
	cases := map[string]struct {
		pod            *cluster.Pod
		count, atLeast *int
	}{
		"没重启过":           {pod(72*time.Hour, 0, 0), n(0), nil},
		"最后一次在三天前":       {pod(96*time.Hour, 4, 72*time.Hour), n(0), nil},
		"创建不到 24 小时":     {pod(5*time.Hour, 4, time.Hour), n(4), nil},
		"累计 4 次、一小时前刚有过": {pod(72*time.Hour, 4, time.Hour), nil, n(1)},
		"什么时候重启的不知道":     {pod(72*time.Hour, 4, 0), nil, nil},
	}
	for name, c := range cases {
		got := restarts24hOf(c.pod, now)
		if fmt.Sprint(deref(got.Count), deref(got.AtLeast)) != fmt.Sprint(deref(c.count), deref(c.atLeast)) {
			t.Errorf("%s：%v / %v", name, deref(got.Count), deref(got.AtLeast))
		}
		if (got.Count == nil) != (got.Note != "") {
			t.Errorf("%s：说不清个数时要写明为什么：%+v", name, got)
		}
	}
}

func deref(v *int) any {
	if v == nil {
		return "不知道"
	}
	return *v
}
