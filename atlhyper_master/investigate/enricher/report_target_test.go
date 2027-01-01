package enricher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// snapshotTargets 按给定的快照、用方案模块同一套规则核对（err 不为空时当成快照读不到）
type snapshotTargets struct {
	snap  *cluster.ClusterSnapshot
	err   error
	calls []string // 收到的「集群|对象」
}

func (f *snapshotTargets) CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error) {
	f.calls = append(f.calls, clusterID+"|"+c.EntityKey())
	if f.err != nil {
		return model.ChangeTargetCheck{}, f.err
	}
	return actions.TargetInSnapshot(f.snap, c), nil
}

// sandboxSnap shop-dev 里：Deployment plan-sandbox（容器 web、sidecar）、Deployment other、StatefulSet plan-sandbox-sts（容器 web）
func sandboxSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "plan-sandbox", Namespace: "shop-dev"},
				Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "web"}, {Name: "sidecar"}}}},
			{Summary: cluster.DeploymentSummary{Name: "other", Namespace: "shop-dev"}},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "plan-sandbox-sts", Namespace: "shop-dev"},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "web"}}}}},
	}
}

const (
	sandboxResources = `{"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"}, "container": %q, "limits": {"memory": "64Mi"}}`
	sandboxRestart   = `{"kind": "restart", "target": {"kind": %q, "namespace": "shop-dev", "name": %q}}`
)

func submitWithTargets(t *testing.T, targets TargetChecker, change string) ([]toolkit.ParamIssue, error) {
	t.Helper()
	_, err := newReportTool(&reportBox{}, "inc-1", targets, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(withChange(change)))
	return toolkit.Issues(err), err
}

func issueAt(issues []toolkit.ParamIssue, field string) (toolkit.ParamIssue, bool) {
	for _, is := range issues {
		if is.Field == field {
			return is, true
		}
	}
	return toolkit.ParamIssue{}, false
}

// 容器名合法但不是这个对象的容器：退回，说明里写清交上来的值和对象实际有的容器（模型改一次就能交上）
func TestReportTool_ContainerNotInClusterRejected(t *testing.T) {
	targets := &snapshotTargets{snap: sandboxSnap()}
	issues, err := submitWithTargets(t, targets, fmt.Sprintf(sandboxResources, "main"))
	if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) != 1 {
		t.Fatalf("要退回、只有一处：%v %+v", err, issues)
	}
	is, ok := issueAt(issues, "proposals[0].change.container")
	if !ok || is.Category != toolkit.IssueInvalidValue || is.Section != SectionChange || is.Value != "main" {
		t.Fatalf("容器那一处：%+v", issues)
	}
	for _, w := range []string{`写成 "main"`, "Deployment shop-dev/plan-sandbox", "web、sidecar"} {
		if !strings.Contains(is.Detail, w) {
			t.Errorf("说明 %q 里要有 %q", is.Detail, w)
		}
	}
	if len(targets.calls) != 1 || targets.calls[0] != "c1|shop-dev/deployment/plan-sandbox" {
		t.Errorf("按这一次的集群核对：%v", targets.calls)
	}
}

// 对象合法但集群里没有：退回；同一命名空间里有同名的别的类型时指出来，否则列出同类的对象名
func TestReportTool_TargetNotInClusterRejected(t *testing.T) {
	for _, c := range []struct {
		kind, name string
		want       []string
	}{
		{"Deployment", "plan-sandbx", []string{"写成 Deployment shop-dev/plan-sandbx", "集群里没有", "other、plan-sandbox"}},
		{"Deployment", "plan-sandbox-sts", []string{"同名的 StatefulSet", "target.kind"}},
		{"DaemonSet", "log-agent", []string{"shop-dev 里没有 DaemonSet"}},
	} {
		issues, err := submitWithTargets(t, &snapshotTargets{snap: sandboxSnap()}, fmt.Sprintf(sandboxRestart, c.kind, c.name))
		is, ok := issueAt(issues, "proposals[0].change.target")
		if !errors.Is(err, toolkit.ErrInvalidParams) || !ok || len(issues) != 1 {
			t.Fatalf("%s %s：要退回对象那一处：%v %+v", c.kind, c.name, err, issues)
		}
		if is.Value != c.kind+" shop-dev/"+c.name || is.Category != toolkit.IssueInvalidValue || is.Section != SectionChange {
			t.Errorf("%s %s：%+v", c.kind, c.name, is)
		}
		for _, w := range c.want {
			if !strings.Contains(is.Detail, w) {
				t.Errorf("%s %s：说明 %q 里要有 %q", c.kind, c.name, is.Detail, w)
			}
		}
	}
}

// 名字都对：照常交上
func TestReportTool_TargetInClusterAccepted(t *testing.T) {
	for _, change := range []string{
		fmt.Sprintf(sandboxResources, "sidecar"),
		fmt.Sprintf(sandboxRestart, "StatefulSet", "plan-sandbox-sts"),
		`{"kind": "scale", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "other"}, "replicas": 2}`,
	} {
		targets := &snapshotTargets{snap: sandboxSnap()}
		if _, err := submitWithTargets(t, targets, change); err != nil || len(targets.calls) != 1 {
			t.Errorf("%s：%v（核对 %v）", change, err, targets.calls)
		}
	}
}

// 核对不了时放行（照旧能交上）：快照读不到、这个集群还没有快照、这一类这一轮没采到、方案模块没接上；并在日志里记一笔
func TestReportTool_TargetCheckSkippedPasses(t *testing.T) {
	var buf bytes.Buffer
	logger.Init(logger.Config{Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })

	stale := sandboxSnap()
	stale.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, Unavailable: true}}
	wrong := fmt.Sprintf(sandboxResources, "main")
	for name, targets := range map[string]TargetChecker{
		"快照读不到":   &snapshotTargets{err: errors.New("boom")},
		"还没有快照":   &snapshotTargets{},
		"这一类没采到":  &snapshotTargets{snap: stale},
		"方案模块没接上": nil,
	} {
		if issues, err := submitWithTargets(t, targets, wrong); err != nil {
			t.Errorf("%s：要放行：%v %+v", name, err, issues)
		}
	}
	reasons := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) != nil || m["msg"] != "交报告时没核对改动的对象与容器" {
			continue
		}
		if m["incident"] != "inc-1" || m["field"] != "proposals[0].change" || m["target"] != "shop-dev/deployment/plan-sandbox" {
			t.Errorf("日志：%v", m)
		}
		reasons[fmt.Sprint(m["reason"])] = true
	}
	for _, r := range []string{model.TargetCheckNoSnapshot, model.TargetCheckNotCollected, "snapshot_unreadable"} {
		if !reasons[r] {
			t.Errorf("日志要记下没核对的原因 %s：%v（全部：%s）", r, reasons, buf.String())
		}
	}
}

// 格式也有问题时一次列全：容器没写或不合规则时说明里带上对象实际有的容器；对象的写法不合格时不核对（先改写法）
func TestReportTool_TargetCheckWithFormatProblems(t *testing.T) {
	// 容器名写错 + 内存写法不对：两处一次列全
	change := `{"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"}, "container": "main", "limits": {"memory": "64MiB"}}`
	issues, _ := submitWithTargets(t, &snapshotTargets{snap: sandboxSnap()}, change)
	if _, ok := issueAt(issues, "proposals[0].change.container"); !ok || len(issues) != 2 {
		t.Errorf("容器与内存两处：%+v", issues)
	}
	// 没写容器 / 容器名不合规则：说明里带上实际的容器
	for _, change := range []string{
		`{"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"}, "limits": {"memory": "64Mi"}}`,
		fmt.Sprintf(sandboxResources, "Web_1"),
	} {
		issues, _ := submitWithTargets(t, &snapshotTargets{snap: sandboxSnap()}, change)
		is, ok := issueAt(issues, "proposals[0].change.container")
		if !ok || len(issues) != 1 || !strings.Contains(is.Detail, "Deployment shop-dev/plan-sandbox 的容器是：web、sidecar") {
			t.Errorf("%s：%+v", change, issues)
		}
	}
	// 对象的写法不合格（名字带命名空间）：只报写法，不核对
	targets := &snapshotTargets{snap: sandboxSnap()}
	issues, _ = submitWithTargets(t, targets, fmt.Sprintf(sandboxRestart, "Deployment", "shop-dev/plan-sandbox"))
	if _, ok := issueAt(issues, "proposals[0].change.target.name"); !ok || len(issues) != 1 || len(targets.calls) != 0 {
		t.Errorf("只报写法、不核对：%+v（核对 %v）", issues, targets.calls)
	}
}

// 深度分析的交报告工具用方案模块核对，按事件所在的集群
func TestRunAnalysis_ReportChecksTargetsWithPlanModule(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	snap := sandboxSnap()
	snap.Deployments[0].Summary.Namespace, snap.Deployments[0].Summary.Name = "demo", "web-app"
	snap.Deployments[0].Template.Containers = []cluster.ContainerDetail{{Name: "app"}}
	sink := &checkingSink{snapshotTargets: snapshotTargets{snap: snap}}
	e := NewEnricher(repo, &captureReportRepo{}, &scriptedAIService{mockAIService: newMockAIService(`{}`), report: liveShapedReport})
	e.SetPlanSink(sink)
	err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: TriggerManual})
	if !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "web") {
		t.Fatalf("容器 web 不在对象里，报告要被退回：%v", err)
	}
	if len(sink.calls) != 1 || sink.calls[0] != "cluster-1|demo/deployment/web-app" {
		t.Errorf("按事件所在的集群核对：%v", sink.calls)
	}
	if len(sink.got) != 0 {
		t.Errorf("被退回的报告不建方案：%+v", sink.got)
	}
}

// checkingSink 方案模块：收建议，也按给定的快照核对对象与容器
type checkingSink struct {
	proposalSink
	snapshotTargets
}

func (s *checkingSink) CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error) {
	return s.snapshotTargets.CheckTarget(clusterID, c)
}

const sandboxRollback = `{"kind": "rollback_image", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"}, "container": %q}`

// sandboxHistory plan-sandbox 第一个容器 web 现在是 web:2；名下的 ReplicaSet 按版本号 1、2…… 依次是 images
func sandboxHistory(images ...string) *cluster.ClusterSnapshot {
	s := sandboxSnap()
	s.Deployments[0].Template.Containers[0].Image = "web:2"
	for i, img := range images {
		s.ReplicaSets = append(s.ReplicaSets, cluster.ReplicaSet{Revision: strconv.Itoa(i + 1), Image: img,
			CommonMeta: kube.CommonMeta{Name: fmt.Sprintf("plan-sandbox-%d", i+1), Namespace: "shop-dev", OwnerKind: "Deployment", OwnerName: "plan-sandbox"}})
	}
	return s
}

// 回到上一次的镜像定不出镜像时退回（不等到建方案时才跳过）：只能回滚第一个容器、名下要有别的镜像；说明里写清为什么
func TestReportTool_RollbackUnresolvedRejected(t *testing.T) {
	// 写成第二个容器
	issues, err := submitWithTargets(t, &snapshotTargets{snap: sandboxHistory("web:1", "web:2")}, fmt.Sprintf(sandboxRollback, "sidecar"))
	is, ok := issueAt(issues, "proposals[0].change.container")
	if !errors.Is(err, toolkit.ErrInvalidParams) || !ok || len(issues) != 1 {
		t.Fatalf("第二个容器要退回容器那一处：%v %+v", err, issues)
	}
	if is.Value != "sidecar" || is.Category != toolkit.IssueInvalidValue || is.Section != SectionChange {
		t.Errorf("容器那一处：%+v", is)
	}
	for _, w := range []string{`写成 "sidecar"`, "只能回滚第一个容器", "Deployment shop-dev/plan-sandbox 的第一个容器是 web"} {
		if !strings.Contains(is.Detail, w) {
			t.Errorf("说明 %q 里要有 %q", is.Detail, w)
		}
	}

	// 名下没有别的镜像
	issues, err = submitWithTargets(t, &snapshotTargets{snap: sandboxHistory("web:2")}, fmt.Sprintf(sandboxRollback, "web"))
	is, ok = issueAt(issues, "proposals[0].change.kind")
	if !errors.Is(err, toolkit.ErrInvalidParams) || !ok || len(issues) != 1 {
		t.Fatalf("没有别的镜像要退回改动类型那一处：%v %+v", err, issues)
	}
	if is.Value != "rollback_image" || is.Category != toolkit.IssueInvalidValue || is.Section != SectionChange {
		t.Errorf("改动类型那一处：%+v", is)
	}
	for _, w := range []string{"Deployment shop-dev/plan-sandbox", "没有别的镜像", "web:2"} {
		if !strings.Contains(is.Detail, w) {
			t.Errorf("说明 %q 里要有 %q", is.Detail, w)
		}
	}

	// 定得出：交上；ReplicaSet 这一轮没采到：不判有没有别的镜像，交上
	stale := sandboxHistory()
	stale.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindReplicaSets, Unavailable: true}}
	for name, snap := range map[string]*cluster.ClusterSnapshot{"定得出": sandboxHistory("web:1", "web:2"), "ReplicaSet 没采到": stale} {
		if issues, err := submitWithTargets(t, &snapshotTargets{snap: snap}, fmt.Sprintf(sandboxRollback, "web")); err != nil {
			t.Errorf("%s：要交上：%v %+v", name, err, issues)
		}
	}
}

// 报告里写了要改 sidecar：退回，说清 sidecar 还不能在这里改、能改的是哪几个，⛔ 不说成没有这个容器（模型会换个写法再试）
func TestReportTool_SidecarRejected(t *testing.T) {
	snap := sandboxSnap()
	snap.Deployments[0].Template.Sidecars = []cluster.ContainerDetail{{Name: "store"}}
	issues, err := submitWithTargets(t, &snapshotTargets{snap: snap}, fmt.Sprintf(sandboxResources, "store"))
	if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) != 1 {
		t.Fatalf("要退回、只有一处：%v %+v", err, issues)
	}
	is, _ := issueAt(issues, "proposals[0].change.container")
	for _, w := range []string{"store 是 sidecar", "还不能在这里改", "web、sidecar"} {
		if !strings.Contains(is.Detail, w) {
			t.Errorf("说明 %q 里要有 %q", is.Detail, w)
		}
	}
}
