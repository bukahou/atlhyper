package profiles

import (
	"context"
	"encoding/base64"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 同一个服务（shop/checkout）在两个环境，各跑在自己的 K8s 命名空间（shop-dev、shop-prod）里
func twoEnvSnapshot() *cluster.ClusterSnapshot {
	pprofPort := []cluster.ContainerPort{{Name: "pprof", ContainerPort: 6060}}
	snap := &cluster.ClusterSnapshot{}
	for _, ns := range []string{"shop-dev", "shop-prod"} {
		snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: "checkout"}, Selector: map[string]string{"app": "checkout"}})
		snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: "checkout-" + ns}, Labels: map[string]string{"app": "checkout"},
			Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", Ports: pprofPort}}})
	}
	snap.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod"},
	}}
	return snap
}

func strp(s string) *string { return &s }

// 按环境认 Pod：给了环境只列那个环境的服务的 Pod（落点各自的 K8s 命名空间）
func TestTargets_ByEnv(t *testing.T) {
	s := NewProfileService(&memProfiles{}, &fakeCommands{}, fakeSnaps{twoEnvSnapshot()}, testClassifier)
	got, _ := s.Targets(context.Background(), "c1", "shop", "checkout", strp("prod"))
	if !got.Instrumented || len(got.Pods) != 1 || got.Pods[0].Name != "checkout-shop-prod" {
		t.Errorf("prod 的 Pod：%+v", got)
	}
}

// 抓取：指令发到 Pod 所在的 K8s 命名空间（不是服务的命名空间）；存下请求带的环境
func TestCapture_EnvAndK8sNamespace(t *testing.T) {
	gopark := [2]string{"runtime.gopark", "/usr/local/go/src/runtime/proc.go"}
	raw := buildProfile(t, [][2]string{{"goroutine", "count"}}, 0, []stack{{[][2]string{gopark, {"shop/a.Wait", "/app/a.go"}}, 1}})
	cmds := &fakeCommands{res: &command.Result{Success: true, Output: base64.StdEncoding.EncodeToString(raw)}}
	repo := &memProfiles{rows: map[string]*database.Profile{}}
	s := NewProfileService(repo, cmds, fakeSnaps{twoEnvSnapshot()}, testClassifier)
	p, err := s.Capture(context.Background(), model.ProfileCaptureRequest{ClusterID: "c1", Namespace: "shop", Service: "checkout", Environment: strp("dev"),
		Pod: "checkout-shop-dev", Kind: "goroutine"}, "alice", 1)
	if err != nil {
		t.Fatal(err)
	}
	if cmds.got.TargetNamespace != "shop-dev" {
		t.Errorf("指令应发到 Pod 所在的 K8s 命名空间，实际 %q", cmds.got.TargetNamespace)
	}
	if p.Environment == nil || *p.Environment != "dev" || repo.rows[p.ID].Env == nil || *repo.rows[p.ID].Env != "dev" {
		t.Errorf("存下的环境：%+v %+v", p.Environment, repo.rows[p.ID].Env)
	}
	if _, err := s.Capture(context.Background(), model.ProfileCaptureRequest{ClusterID: "c1", Namespace: "shop", Service: "checkout", Environment: strp("prod"),
		Pod: "checkout-shop-dev", Kind: "goroutine"}, "alice", 1); err == nil {
		t.Error("prod 的服务没有这个 Pod，应拒绝")
	}
}

// 不带环境的请求（以前的页面、方案）：服务只有一个环境时记下它；几个环境时记不知道（nil）；
// 服务的命名空间与 K8s 命名空间相同时指令照旧发到它（阳性对照）
func TestCapture_EnvDerived(t *testing.T) {
	gopark := [2]string{"runtime.gopark", "/usr/local/go/src/runtime/proc.go"}
	raw := buildProfile(t, [][2]string{{"goroutine", "count"}}, 0, []stack{{[][2]string{gopark, {"shop/a.Wait", "/app/a.go"}}, 1}})
	one := shopSnapshot()
	one.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev"}}}
	for name, c := range map[string]struct {
		snap *cluster.ClusterSnapshot
		pod  string
		want *string
		ns   string
	}{
		"一个环境": {one, "checkout-1", strp("dev"), "shop"},
		"没有服务清单": {shopSnapshot(), "checkout-1", nil, "shop"},
	} {
		cmds := &fakeCommands{res: &command.Result{Success: true, Output: base64.StdEncoding.EncodeToString(raw)}}
		repo := &memProfiles{rows: map[string]*database.Profile{}}
		s := NewProfileService(repo, cmds, fakeSnaps{c.snap}, testClassifier)
		p, err := s.Capture(context.Background(), model.ProfileCaptureRequest{ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: c.pod, Kind: "goroutine"}, "alice", 1)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		got := repo.rows[p.ID].Env
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s：存下的环境 %v，应为 %v", name, got, c.want)
		}
		if cmds.got.TargetNamespace != c.ns {
			t.Errorf("%s：指令的命名空间 %q", name, cmds.got.TargetNamespace)
		}
	}
	// 两个环境：不知道是哪个
	if env := envOfCapture(twoEnvSnapshot(), "shop", "checkout", nil); env != nil {
		t.Errorf("两个环境时应记不知道：%v", *env)
	}
}
