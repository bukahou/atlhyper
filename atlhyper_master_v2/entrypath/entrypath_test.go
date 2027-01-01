package entrypath

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// testSnapshot 两个网关：main 由网关实现自己管端点（Service 没有选择器），inner 背后是一个 Deployment；
// shop.example.com 经 HTTPRoute 挂在 main 上，api.example.com 挂在 inner 上，legacy.example.com 是原生 Ingress
func testSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		HTTPRoutes: []cluster.HTTPRoute{
			{Namespace: "shop", Name: "web", Hostnames: []string{"shop.example.com"}, Parents: []string{"gw/main"}, Backends: []string{"shop/web:80"}},
			{Namespace: "shop", Name: "api", Hostnames: []string{"api.example.com"}, Parents: []string{"edge/inner"}, Backends: []string{"shop/api:80"}},
		},
		Gateways: []cluster.Gateway{{Namespace: "gw", Name: "main", ClassName: "class-a"}, {Namespace: "edge", Name: "inner", ClassName: "class-b"}},
		Ingresses: []cluster.Ingress{{
			Summary: cluster.IngressSummary{Namespace: "legacy", Name: "site"},
			Spec:    cluster.IngressSpec{IngressClassName: "nginx", Rules: []cluster.IngressRule{{Host: "legacy.example.com"}}},
		}},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "gw", Name: "gw-main"}, Labels: map[string]string{serviceresolve.GatewayNameLabel: "main"}},
			{Summary: cluster.ServiceSummary{Namespace: "edge", Name: "gw-inner"}, Labels: map[string]string{serviceresolve.GatewayNameLabel: "inner"}, Selector: map[string]string{"app": "inner-proxy"}},
		},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "edge", Name: "inner-proxy-1", OwnerKind: "Deployment", OwnerName: "inner-proxy"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "edge", Name: "inner-proxy-1-a", OwnerKind: "ReplicaSet", OwnerName: "inner-proxy-1"}, Labels: map[string]string{"app": "inner-proxy"}}},
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "edge", Name: "tunnel"}},
			{Summary: cluster.DeploymentSummary{Namespace: "edge", Name: "inner-proxy"}},
		},
		DaemonSets: []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "kube-system", Name: "proxy"}}},
	}
}

func TestDerive_GatewaysAndIngresses(t *testing.T) {
	d := Derive(testSnapshot())
	if !d.HasSnapshot || len(d.Gateways) != 2 || len(d.Ingresses) != 1 {
		t.Fatalf("两个网关、一个 Ingress：%+v", d)
	}
	inner, main := d.Gateways[0], d.Gateways[1] // 按命名空间、名字排
	if inner.Name != "inner" || inner.ClassName != "class-b" || inner.Workload == nil || inner.Workload.Kind != "Deployment" || inner.Workload.Name != "inner-proxy" || inner.WorkloadUnknown != "" {
		t.Errorf("inner 背后的工作负载按 Service 的选择器认出：%+v %+v", inner, inner.Workload)
	}
	if main.Name != "main" || main.Workload != nil || main.WorkloadUnknown != serviceresolve.GatewayWorkloadNoSelector {
		t.Errorf("main 推不出（Service 没有选择器），不猜：%+v", main)
	}
	if strings.Join(main.Hosts, ",") != "shop.example.com" || strings.Join(main.Routes, ",") != "shop/web" {
		t.Errorf("main 挂的路由与域名：%+v", main)
	}
	if ing := d.Ingresses[0]; ing.Name != "site" || ing.ClassName != "nginx" || strings.Join(ing.Hosts, ",") != "legacy.example.com" {
		t.Errorf("原生 Ingress：%+v", ing)
	}
	if d := Derive(nil); d.HasSnapshot || len(d.Gateways) != 0 || d.Gateways == nil || d.Ingresses == nil {
		t.Errorf("没有快照：空列表而不是 null：%+v", d)
	}
}

func TestIncidentHosts(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Routes: []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}}}
	if hosts, entry := IncidentHosts("shop/ingress/web", nil, snap); !entry || strings.Join(hosts, ",") != "shop.example.com" {
		t.Errorf("主体是入口：%v %v", hosts, entry)
	}
	if hosts, entry := IncidentHosts("shop/deployment/web", []string{"api.example.com"}, snap); !entry || strings.Join(hosts, ",") != "api.example.com" {
		t.Errorf("外部探测类检测开的：%v %v", hosts, entry)
	}
	if _, entry := IncidentHosts("shop/deployment/web", nil, snap); entry {
		t.Error("其余事件不是入口事件")
	}
}

// fakeComponents 声明的清单（内存）
type fakeComponents struct {
	rows    []*database.EntryComponent
	listErr error
	nextID  int64
}

func (f *fakeComponents) List(_ context.Context, clusterID string) ([]*database.EntryComponent, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := []*database.EntryComponent{}
	for _, r := range f.rows {
		if r.ClusterID == clusterID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeComponents) Create(_ context.Context, c *database.EntryComponent, max int) (int64, error) {
	n := 0
	for _, r := range f.rows {
		if r.ClusterID == c.ClusterID {
			if r.Namespace == c.Namespace && r.Kind == c.Kind && r.Name == c.Name {
				return 0, database.ErrEntryComponentExists
			}
			n++
		}
	}
	if n >= max {
		return 0, database.ErrEntryComponentLimit
	}
	f.nextID++
	cp := *c
	cp.ID = f.nextID
	f.rows = append(f.rows, &cp)
	return cp.ID, nil
}

func (f *fakeComponents) Delete(_ context.Context, clusterID string, id int64) (bool, error) {
	for i, r := range f.rows {
		if r.ClusterID == clusterID && r.ID == id {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

type fakeSnapshots map[string]*cluster.ClusterSnapshot

func (f fakeSnapshots) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if s, ok := f[clusterID]; ok {
		return s, nil
	}
	return nil, errors.New("no snapshot")
}

type fakeRegistry map[string]bool

func (f fakeRegistry) GetByID(_ context.Context, clusterID string) (*database.Cluster, error) {
	if f[clusterID] {
		return &database.Cluster{ClusterID: clusterID}, nil
	}
	return nil, nil
}

func newTestService(repo *fakeComponents) *Service {
	s := NewEntryPathService(repo, fakeSnapshots{"c1": testSnapshot()}, fakeRegistry{"c1": true, "c-offline": true})
	s.now = func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) }
	return s
}

func str(s string) *string { return &s }

func TestDeclare_Validation(t *testing.T) {
	ctx := context.Background()
	s := newTestService(&fakeComponents{})
	cases := []struct {
		name           string
		in             model.EntryComponentInput
		field, problem string
	}{
		{"缺命名空间", model.EntryComponentInput{Kind: str("Deployment"), Name: str("tunnel")}, "namespace", ProblemRequired},
		{"种类不在名单里", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Pod"), Name: str("tunnel")}, "kind", ProblemNotAllowed},
		{"种类大小写不对", model.EntryComponentInput{Namespace: str("edge"), Kind: str("deployment"), Name: str("tunnel")}, "kind", ProblemNotAllowed},
		{"命名空间不合法", model.EntryComponentInput{Namespace: str("Edge_1"), Kind: str("Deployment"), Name: str("tunnel")}, "namespace", ProblemFormat},
		{"名字不合法", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel/x")}, "name", ProblemFormat},
		{"说明太长", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel"), Note: strings.Repeat("说", model.EntryComponentNoteMax+1)}, "note", ProblemTooLong},
	}
	for _, c := range cases {
		_, err := s.Declare(ctx, "c1", c.in, "alice")
		var p *InputProblem
		if !errors.As(err, &p) || p.Field != c.field || p.Problem != c.problem {
			t.Errorf("%s：%v，want %s %s", c.name, err, c.field, c.problem)
		}
	}
	if _, err := s.Declare(ctx, "nope", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel")}, "alice"); !errors.Is(err, database.ErrClusterNotFound) {
		t.Errorf("没有登记、也没有快照的集群：%v", err)
	}
}

func TestDeclare_DuplicateAndLimit(t *testing.T) {
	ctx := context.Background()
	repo := &fakeComponents{}
	s := newTestService(repo)
	in := model.EntryComponentInput{Namespace: str(" edge "), Kind: str("Deployment"), Name: str("tunnel"), Note: " 公网流量先经过它 "}
	v, err := s.Declare(ctx, "c1", in, "alice")
	if err != nil || v.Namespace != "edge" || v.Note != "公网流量先经过它" || v.CreatedBy != "alice" || v.CreatedAt != "2026-12-07T10:00:00Z" {
		t.Fatalf("声明一项（去掉首尾空白）：%+v %v", v, err)
	}
	var p *InputProblem
	if _, err := s.Declare(ctx, "c1", in, "alice"); !errors.As(err, &p) || p.Field != "name" || p.Problem != ProblemDuplicate {
		t.Errorf("同一项再加：%v", err)
	}
	for i := 1; i < model.EntryComponentMax; i++ {
		if _, err := s.Declare(ctx, "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("relay-" + string(rune('a'+i)))}, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Declare(ctx, "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("one-more")}, "alice"); !errors.As(err, &p) || p.Problem != ProblemLimit || p.Params["max"] != model.EntryComponentMax {
		t.Errorf("满了再加：%v", err)
	}
	if err := s.Remove(ctx, "c1", v.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, "c1", v.ID); !errors.Is(err, model.ErrEntryComponentNotFound) {
		t.Errorf("删过的再删：%v", err)
	}
	// 集群离线（没有快照）但登记过：照样能声明，「也允许直接填」
	if _, err := s.Declare(ctx, "c-offline", model.EntryComponentInput{Namespace: str("edge"), Kind: str("DaemonSet"), Name: str("proxy")}, "alice"); err != nil {
		t.Errorf("离线的已登记集群：%v", err)
	}
}

func TestView_CandidatesAndOptions(t *testing.T) {
	ctx := context.Background()
	repo := &fakeComponents{}
	s := newTestService(repo)
	if _, err := s.Declare(ctx, "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel")}, "alice"); err != nil {
		t.Fatal(err)
	}
	v, err := s.View(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Declared) != 1 || v.Declared[0].Name != "tunnel" {
		t.Errorf("声明的：%+v", v.Declared)
	}
	var names []string
	for _, c := range v.Candidates {
		names = append(names, c.Namespace+"/"+c.Kind+"/"+c.Name)
	}
	if strings.Join(names, ",") != "edge/Deployment/inner-proxy,kube-system/DaemonSet/proxy" {
		t.Errorf("可选的工作负载（已声明的不列，按命名空间、种类、名字排）：%v", names)
	}
	if strings.Join(v.Options.Kinds, ",") != "Deployment,DaemonSet,StatefulSet" || v.Options.MaxItems != model.EntryComponentMax || v.Options.NoteMaxLength != model.EntryComponentNoteMax {
		t.Errorf("可选项从后端给：%+v", v.Options)
	}
	if !v.Derived.HasSnapshot || len(v.Derived.Gateways) != 2 {
		t.Errorf("自动推的：%+v", v.Derived)
	}
	off, err := s.View(ctx, "c-offline")
	if err != nil || off.Derived.HasSnapshot || off.Candidates == nil || off.Declared == nil {
		t.Errorf("离线集群：空列表、没有快照：%+v %v", off, err)
	}
}

func TestForIncident_ReasonsWithAndWithoutDeclared(t *testing.T) {
	ctx := context.Background()
	snap := testSnapshot()
	snap.Routes = []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}, {Host: "api.example.com", Backends: []string{"shop/api"}}}

	// 没有声明：只有自动推的（入口 api 挂的网关 inner 背后的 Deployment）
	s := newTestService(&fakeComponents{})
	p := s.ForIncident(ctx, "c1", "shop/ingress/api", nil, snap)
	if p == nil || len(p.Declared) != 0 || p.DeclaredUnavailable {
		t.Fatalf("入口事件、没有声明：%+v", p)
	}
	reasons := p.RelatedReasons()
	if r, ok := reasons["edge/deployment/inner-proxy"]; !ok || r.Code != phrases.CodeChangesRelatedEntryGatewayWorkload || r.Params["name"] != "inner" {
		t.Errorf("网关背后的工作负载有关：%+v", reasons)
	}
	if r, ok := reasons["edge/gateway/inner"]; !ok || r.Code != phrases.CodeChangesRelatedEntryGateway {
		t.Errorf("网关对象有关：%+v", reasons)
	}
	if _, ok := reasons["edge/deployment/tunnel"]; ok {
		t.Error("没有声明时隧道不算有关")
	}

	// 声明了隧道：所有入口都经过它
	repo := &fakeComponents{}
	s = newTestService(repo)
	if _, err := s.Declare(ctx, "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel"), Note: "公网流量先经过它"}, "alice"); err != nil {
		t.Fatal(err)
	}
	p = s.ForIncident(ctx, "c1", "shop/ingress/web", nil, snap)
	reasons = p.RelatedReasons()
	if r, ok := reasons["edge/deployment/tunnel"]; !ok || r.Code != phrases.CodeChangesRelatedEntryDeclaredNote || r.Params["note"] != "公网流量先经过它" {
		t.Errorf("声明的组件有关，并写出说明：%+v", reasons)
	}
	if _, ok := reasons["edge/deployment/inner-proxy"]; ok {
		t.Error("入口 web 挂的是 main 网关，inner 背后的工作负载与它无关")
	}

	// 不是入口事件：nil，变更关联照旧
	if p := s.ForIncident(ctx, "c1", "shop/deployment/web", nil, snap); p != nil {
		t.Errorf("其余事件没有入口路径：%+v", p)
	}
	// 声明的清单读失败：照样给自动推的，标出没读到
	s = newTestService(&fakeComponents{listErr: errors.New("db down")})
	if p := s.ForIncident(ctx, "c1", "shop/ingress/web", nil, snap); p == nil || !p.DeclaredUnavailable {
		t.Errorf("读不到声明：%+v", p)
	}
}

func TestDescribeForModel(t *testing.T) {
	snap := testSnapshot()
	snap.Routes = []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}}
	ctx := context.Background()

	empty := newTestService(&fakeComponents{}).ForIncident(ctx, "c1", "shop/ingress/web", nil, snap)
	text := empty.DescribeForModel()
	for _, want := range []string{"shop.example.com", "HTTPRoute shop/web", "gw/main", "推不出", "网关之前经过什么没有声明"} {
		if !strings.Contains(text, want) {
			t.Errorf("清单为空时缺「%s」：\n%s", want, text)
		}
	}

	repo := &fakeComponents{}
	s := newTestService(repo)
	if _, err := s.Declare(ctx, "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel"), Note: "公网流量先经过它"}, "alice"); err != nil {
		t.Fatal(err)
	}
	text = s.ForIncident(ctx, "c1", "shop/ingress/web", nil, snap).DescribeForModel()
	for _, want := range []string{"Deployment edge/tunnel", "公网流量先经过它", "所有从外面进来的入口都经过"} {
		if !strings.Contains(text, want) {
			t.Errorf("有声明时缺「%s」：\n%s", want, text)
		}
	}
	if strings.Contains(text, "没有声明") {
		t.Errorf("有声明时不写「没有声明」：\n%s", text)
	}
	var nilPath *Path
	if nilPath.DescribeForModel() != "" || len(nilPath.RelatedReasons()) != 0 {
		t.Error("不是入口事件：没有这一节、没有关联理由")
	}
}

// 从外面进来要经过的工作负载：声明的管全部域名，网关背后的只管挂在它上面的
func TestEntryWorkloads(t *testing.T) {
	repo := &fakeComponents{}
	svc := newTestService(repo)
	if _, err := svc.Declare(t.Context(), "c1", model.EntryComponentInput{Namespace: str("edge"), Kind: str("Deployment"), Name: str("tunnel")}, "alice"); err != nil {
		t.Fatal(err)
	}
	list, err := svc.EntryWorkloads(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	covers := map[string][2]bool{}
	for _, w := range list {
		covers[w.Key] = [2]bool{w.Covers("a.example.com"), w.Covers("elsewhere.example.org")}
	}
	if got := covers["edge/deployment/tunnel"]; got != [2]bool{true, true} {
		t.Errorf("声明的组件：%v（%v）", got, covers)
	}
	if len(covers) != 2 {
		t.Errorf("该有声明的与网关背后的两个：%v", covers)
	}
	for key, got := range covers {
		if key != "edge/deployment/tunnel" && got[1] {
			t.Errorf("网关 %s 只管挂在它上面的域名：%v", key, got)
		}
	}
}
