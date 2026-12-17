package profiles

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

type fakeCommands struct {
	got     *model.CreateCommandRequest
	timeout time.Duration
	res     *command.Result
	err     error
}

func (f *fakeCommands) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error) {
	f.got, f.timeout = req, timeout
	return f.res, f.err
}

type memProfiles struct{ rows map[string]*database.Profile }

func (m *memProfiles) Create(_ context.Context, p *database.Profile) error {
	m.rows[p.ID] = p
	return nil
}
func (m *memProfiles) Get(_ context.Context, id string) (*database.Profile, error) {
	return m.rows[id], nil
}
func (m *memProfiles) GetByRequester(_ context.Context, requestedBy string) (*database.Profile, error) {
	var out *database.Profile
	for _, r := range m.rows {
		if r.RequestedBy == requestedBy && (out == nil || r.CapturedAt.After(out.CapturedAt)) {
			cp := *r
			cp.TreeGz = nil
			out = &cp
		}
	}
	return out, nil
}
func (m *memProfiles) ListByService(_ context.Context, _, _, service string, _ *string, _ int) ([]*database.Profile, error) {
	out := []*database.Profile{}
	for _, r := range m.rows {
		if r.Service == service {
			cp := *r
			cp.TreeGz = nil
			out = append(out, &cp)
		}
	}
	return out, nil
}
func (m *memProfiles) DeleteBefore(context.Context, time.Time) (int64, error) { return 0, nil }

func shopSnapshot() *cluster.ClusterSnapshot {
	pprofPort := []cluster.ContainerPort{{Name: "pprof", ContainerPort: 6060}}
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "cart"}, Selector: map[string]string{"app": "cart"}},
		},
	}
	snap.Pods = []cluster.Pod{
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Labels: map[string]string{"app": "checkout"}, Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", Ports: pprofPort}}},
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "cart-1"}, Labels: map[string]string{"app": "cart"}, Containers: []cluster.PodContainerDetail{{Name: "app"}}},
		{Summary: cluster.PodSummary{Namespace: "other", Name: "checkout-x"}, Labels: map[string]string{"app": "checkout"}, Containers: []cluster.PodContainerDetail{{Name: "app", Ports: pprofPort}}},
	}
	return snap
}

func TestTargets(t *testing.T) {
	s := NewProfileService(&memProfiles{}, &fakeCommands{}, fakeSnaps{shopSnapshot()}, testClassifier)
	ctx := context.Background()
	got, _ := s.Targets(ctx, "c1", "shop", "checkout", nil)
	if !got.Instrumented || len(got.Pods) != 1 || got.Pods[0].Name != "checkout-1" || !got.Pods[0].Ready {
		t.Errorf("同命名空间、选择器选中、有 pprof 端口：%+v", got)
	}
	if got, _ := s.Targets(ctx, "c1", "shop", "cart", nil); got.Instrumented || got.Reason != "no_pprof_port" {
		t.Errorf("没有剖析端口：%+v", got)
	}
	if got, _ := s.Targets(ctx, "c1", "shop", "nope", nil); got.Instrumented || got.Reason != "no_pods" || got.Pods == nil {
		t.Errorf("没有这个服务：%+v", got)
	}
}

// 链路名与 K8s 名不同、服务 15 分钟没请求（不在最近的服务列表里）：按 Agent 记下的对应照样认出 Pod，不变成「没接入」
func TestTargets_IdleRenamedService(t *testing.T) {
	snap := shopSnapshot()
	snap.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}}}
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}}
	snap.Pods[0].Summary.OwnerKind, snap.Pods[0].Summary.OwnerName = "ReplicaSet", "checkout-7d"
	snap.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout-dev", Workload: "checkout"}}}
	s := NewProfileService(&memProfiles{}, &fakeCommands{}, fakeSnaps{snap}, testClassifier)
	if got, _ := s.Targets(context.Background(), "c1", "shop", "checkout-dev", nil); !got.Instrumented || len(got.Pods) != 1 {
		t.Errorf("认出 checkout-dev 的 Pod：%+v", got)
	}
}

func TestCapture(t *testing.T) {
	gopark := [2]string{"runtime.gopark", "/usr/local/go/src/runtime/proc.go"}
	raw := buildProfile(t, [][2]string{{"goroutine", "count"}}, 0, []stack{{[][2]string{gopark, {"shop/a.Wait", "/app/a.go"}}, 3}})
	cmds := &fakeCommands{res: &command.Result{Success: true, Output: base64.StdEncoding.EncodeToString(raw)}}
	repo := &memProfiles{rows: map[string]*database.Profile{}}
	s := NewProfileService(repo, cmds, fakeSnaps{shopSnapshot()}, testClassifier)
	ctx := context.Background()

	p, err := s.Capture(ctx, model.ProfileCaptureRequest{ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "checkout-1", Kind: "goroutine"}, "alice", 7)
	if err != nil {
		t.Fatal(err)
	}
	if cmds.got.Action != command.ActionCaptureProfile || cmds.got.TargetName != "checkout-1" || cmds.got.Source != command.SourceWeb || cmds.got.UserID != 7 || cmds.timeout != captureMargin {
		t.Errorf("下发的指令：%+v %v", cmds.got, cmds.timeout)
	}
	if p.Total.Value != 3 || p.RequestedBy.Name != "alice" || p.Tree.Value != 3 || len(repo.rows) != 1 {
		t.Errorf("存下并返回：%+v", p)
	}
	back, err := s.Get(ctx, p.ID)
	if err != nil || back.Tree.Value != 3 || back.Note == nil {
		t.Errorf("读回：%+v %v", back, err)
	}
	list, _ := s.List(ctx, "c1", "shop", "checkout", nil)
	if len(list.Items) != 1 || list.Items[0].ID != p.ID {
		t.Errorf("列表：%+v", list)
	}
	if _, err := s.Get(ctx, "prof-nope"); !errors.Is(err, model.ErrProfileNotFound) {
		t.Errorf("没有：%v", err)
	}
}

func TestCapture_Refused(t *testing.T) {
	cmds := &fakeCommands{res: &command.Result{Success: true}}
	s := NewProfileService(&memProfiles{rows: map[string]*database.Profile{}}, cmds, fakeSnaps{shopSnapshot()}, testClassifier)
	ctx := context.Background()
	cases := map[string]model.ProfileCaptureRequest{
		"别的服务的 Pod": {ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "cart-1", Kind: "heap"},
		"别的命名空间的同名": {ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "checkout-x", Kind: "heap"},
		"CPU 秒数不对":  {ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "checkout-1", Kind: "cpu", Seconds: 5},
		"缺 Pod":     {ClusterID: "c1", Namespace: "shop", Service: "checkout", Kind: "heap"},
	}
	for name, req := range cases {
		cmds.got = nil
		if _, err := s.Capture(ctx, req, "alice", 1); !IsTargetError(err) || cmds.got != nil {
			t.Errorf("%s：应拒绝且不下发：%v", name, err)
		}
	}
	failing := NewProfileService(&memProfiles{rows: map[string]*database.Profile{}}, &fakeCommands{res: &command.Result{Success: false, Code: command.CodeTimeout}}, fakeSnaps{shopSnapshot()}, testClassifier)
	if _, err := failing.Capture(ctx, model.ProfileCaptureRequest{ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "checkout-1", Kind: "cpu", Seconds: 10}, "alice", 1); !errors.Is(err, model.ErrProfileUnreached) {
		t.Errorf("Agent 没抓到：%v", err)
	}
}

func TestRequesterOf(t *testing.T) {
	if r := requesterOf("plan:plan-1"); r.Kind != "plan" || r.PlanID != "plan-1" {
		t.Errorf("%+v", r)
	}
	if r := requesterOf("alice"); r.Kind != "user" || r.Name != "alice" {
		t.Errorf("%+v", r)
	}
}
