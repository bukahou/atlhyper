package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestServiceDetail(t *testing.T) {
	now := time.Now()
	replicas := int32(3)
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{
			Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 3, Ready: 2, Updated: 3},
			Spec:    cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{
				Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v2", Requests: map[string]string{"cpu": "200m"}, Limits: map[string]string{"memory": "512Mi"},
					Envs: []cluster.EnvVar{{Name: "A", Value: "1"}, {Name: "B", ValueFrom: "configmap:checkout-env"}, {Name: "C", ValueFrom: "secret:checkout-secret"}}}},
				Volumes: []cluster.VolumeSpec{{Name: "cfg", Type: "ConfigMap", Source: "checkout-config"}, {Name: "s", Type: "Secret", Source: "tls"}},
			},
		}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7d-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-7d"}}},
		Events: []cluster.Event{
			{CommonMeta: model_v3.CommonMeta{Name: "e1"}, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d-a"}, Reason: "Unhealthy", LastTimestamp: now.Add(-time.Minute)},
			{CommonMeta: model_v3.CommonMeta{Name: "e2"}, InvolvedObject: model_v3.ResourceRef{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Reason: "ScalingReplicaSet", LastTimestamp: now},
			{CommonMeta: model_v3.CommonMeta{Name: "e3"}, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "other"}, Reason: "Other", LastTimestamp: now},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 30, SpanCount: 100, SuccessRate: 0.99, P95Ms: 410}},
			APMOperations: []apm.OperationStats{
				{ServiceName: "checkout", OperationName: "GET /cart", P95Ms: 40, SuccessRate: 1},
				{ServiceName: "checkout", OperationName: "POST /checkout", P95Ms: 410, SuccessRate: 0.91},
				{ServiceName: "gateway", OperationName: "GET /", P95Ms: 999},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}, {Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"}, {Id: "postgresql:inv", Name: "postgresql:inv", Type: "database"}, {Id: "shop/auth", Name: "auth", Namespace: "shop", Type: "service"}},
				Edges: []apm.TopologyEdge{
					{Source: "shop/gateway", Target: "shop/checkout", RPS: 30, TimeSharePct: 90},
					{Source: "shop/checkout", Target: "shop/auth", RPS: 30, AvgMs: 5, TimeSharePct: 6},
					{Source: "shop/checkout", Target: "postgresql:inv", RPS: 60, AvgMs: 8, ErrorRate: 0.01, TimeSharePct: 38},
				},
			},
		},
	}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if d == nil {
		t.Fatal("应当找到")
	}
	if len(d.Operations) != 2 || d.Operations[0].Name != "POST /checkout" || d.Operations[0].ErrorPct != 9 {
		t.Errorf("接口只取这个服务的、按 P95 从慢到快：%+v", d.Operations)
	}
	if len(d.Callers) != 1 || d.Callers[0].Name != "gateway" || d.Callers[0].TimeSharePct != 0 {
		t.Errorf("谁调用它（不带时间占比）：%+v", d.Callers)
	}
	if len(d.Callees) != 2 || d.Callees[0].Name != "postgresql:inv" || d.Callees[0].Type != "database" || d.Callees[0].Namespace != "" || d.Callees[0].ErrorPct != 1 {
		t.Errorf("它调用谁，按时间占比：%+v", d.Callees)
	}
	// 旧版 Agent（拓扑里没有调用一侧的聚合）：服务之间按被调方的记录算并标明，⛔ 不当成没有；数据库本来就按调用一侧
	if c := d.Callers[0]; c.Basis != model.CallBasisCallee || c.CalleeCalls != nil || c.Mismatch != "" {
		t.Errorf("旧版 Agent 的依据：%+v", c)
	}
	if c := d.Callees[0]; c.Basis != model.CallBasisCaller {
		t.Errorf("数据库的依据：%+v", c)
	}
	w := d.Workload
	if w == nil || w.Kind != "deployment" || w.Ready != 2 || w.Desired != 3 || w.EnvCount != 3 {
		t.Fatalf("工作负载：%+v", w)
	}
	if len(w.ConfigMaps) != 2 || w.ConfigMaps[0] != "checkout-config" || w.ConfigMaps[1] != "checkout-env" {
		t.Errorf("引用与挂载的 ConfigMap（Secret 不算）：%v", w.ConfigMaps)
	}
	if c := w.Containers[0]; c.CPURequest != "200m" || c.MemoryLimit != "512Mi" || c.CPULimit != "" {
		t.Errorf("容器资源：%+v", c)
	}
	// 环境变量逐条给（字面值由网关按权限裁剪）
	if envs := w.Containers[0].Envs; len(envs) != 3 {
		t.Errorf("环境变量：%+v", envs)
	}
	if len(d.Events) != 2 || d.Events[0].Reason != "ScalingReplicaSet" {
		t.Errorf("工作负载自己与名下 Pod 的事件，新的在前：%+v", d.Events)
	}
	if !d.Service.Traced {
		t.Error("链路里有的服务 traced 为 true")
	}
	if serviceDetail(snap, "c1", "shop", "nope", nil, nil) != nil {
		t.Error("链路里没有、也没有同名 K8s Service 的返回 nil")
	}
}

// 没有链路数据的服务：有同名、带选择器的 K8s Service 就能打开，请求类的数与调用关系为空
func TestServiceDetail_Untraced(t *testing.T) {
	replicas := int32(1)
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "controller"}, Selector: map[string]string{"app": "controller"}},
			{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "external"}},
		},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "controller-1", OwnerKind: "Deployment", OwnerName: "controller"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "ops", Name: "controller-1-a", OwnerKind: "ReplicaSet", OwnerName: "controller-1"}, Labels: map[string]string{"app": "controller"},
			Status: cluster.PodStatus{Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}}}},
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "ops", Name: "controller", Replicas: 1, Ready: 1}, Spec: cluster.DeploymentSpec{Replicas: &replicas}},
			{Summary: cluster.DeploymentSummary{Namespace: "ops", Name: "worker", Replicas: 1, Ready: 1}, Spec: cluster.DeploymentSpec{Replicas: &replicas}},
		},
	}
	d := serviceDetail(snap, "c1", "ops", "controller", nil, nil)
	if d == nil {
		t.Fatal("快照里没有链路数据、但有同名 Service：应当找到")
	}
	s := d.Service
	if s.Traced || s.Name != "controller" || s.Namespace != "ops" || s.Status.Code != model.ServiceUnknown || s.Pods == nil || *s.Pods != (model.ServicePods{Ready: 1, Total: 1}) || s.Series.RPS == nil {
		t.Errorf("服务这一行：%+v", s)
	}
	if d.Workload == nil || d.Workload.Name != "controller" {
		t.Errorf("同名工作负载照常取：%+v", d.Workload)
	}
	if d.Operations == nil || len(d.Operations) != 0 || d.Callers == nil || d.Callees == nil || d.Series.At == nil || len(d.Series.At) != 0 {
		t.Errorf("没有链路时接口、调用关系、曲线是空数组：%+v", d)
	}
	if serviceDetail(snap, "c1", "ops", "external", nil, nil) != nil {
		t.Error("没有选择器的 Service（不指向 Pod）不算服务")
	}
	if serviceDetail(snap, "c1", "ops", "worker", nil, nil) != nil {
		t.Error("只有工作负载、没有同名 Service 的不算服务")
	}
}

// 用 envFrom 整份引用的 ConfigMap：算进「配置来自」，它的每个键（带前缀）算一个环境变量、逐条列出，值来自这个 ConfigMap；
// 快照里找不到这个 ConfigMap 时只算进「配置来自」
// envFrom 整份引用的 Secret：只给 Secret 的名字（页面写一行「另有来自 Secret <名字> 的全部键」），不列键名、不算进个数
func TestServiceDetail_EnvFromSecretNamedOnly(t *testing.T) {
	replicas := int32(1)
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{
			Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 1, Ready: 1},
			Spec:    cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{
				{Name: "app", Image: "app:v2", Envs: []cluster.EnvVar{{Name: "A", Value: "1"}},
					EnvFrom: []cluster.EnvFromSource{
						{Kind: cluster.EnvFromSecret, Name: "checkout-secret"},
						{Kind: cluster.EnvFromSecret, Name: "db-cred", Prefix: "DB_"},
						{Kind: cluster.EnvFromSecret, Name: "checkout-secret"},
					}},
				{Name: "sidecar", Image: "proxy:v1"},
			}},
		}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 1}}},
	}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if d == nil || d.Workload == nil {
		t.Fatal("应当认出工作负载")
	}
	w := d.Workload
	if w.EnvCount != 1 || len(w.Containers[0].Envs) != 1 {
		t.Errorf("Secret 的键不展开、不算个数：%d %+v", w.EnvCount, w.Containers[0].Envs)
	}
	if got := w.Containers[0].EnvFromSecrets; len(got) != 2 || got[0] != "checkout-secret" || got[1] != "db-cred" {
		t.Errorf("整份引用的 Secret（去重、按出现顺序）：%v", got)
	}
	if got := w.Containers[1].EnvFromSecrets; got == nil || len(got) != 0 {
		t.Errorf("没有引用时是空数组：%#v", got)
	}
	if len(w.ConfigMaps) != 0 {
		t.Errorf("Secret 不算进「配置来自」：%v", w.ConfigMaps)
	}
}

func TestServiceDetail_EnvFromConfigMap(t *testing.T) {
	replicas := int32(1)
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{
			Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 1, Ready: 1},
			Spec:    cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v2",
				Envs: []cluster.EnvVar{{Name: "A", Value: "1"}},
				EnvFrom: []cluster.EnvFromSource{
					{Kind: cluster.EnvFromConfigMap, Name: "checkout-env"},
					{Kind: cluster.EnvFromConfigMap, Name: "shared", Prefix: "S_"},
					{Kind: cluster.EnvFromConfigMap, Name: "missing"},
				}}}},
		}},
		ConfigMaps: []cluster.ConfigMap{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-env"}, DataKeys: []string{"LOG_LEVEL", "PORT"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "shared"}, DataKeys: []string{"REGION"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "other", Name: "checkout-env"}, DataKeys: []string{"X", "Y", "Z"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 1}}},
	}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if d == nil || d.Workload == nil {
		t.Fatal("应当认出工作负载")
	}
	w := d.Workload
	if want := []string{"checkout-env", "missing", "shared"}; len(w.ConfigMaps) != 3 || w.ConfigMaps[0] != want[0] || w.ConfigMaps[1] != want[1] || w.ConfigMaps[2] != want[2] {
		t.Errorf("配置来自：%v", w.ConfigMaps)
	}
	if w.EnvCount != 4 {
		t.Errorf("环境变量个数 = %d，要 4（A + checkout-env 两个键 + shared 一个键）", w.EnvCount)
	}
	envs := w.Containers[0].Envs
	got := map[string]string{}
	for _, e := range envs {
		got[e.Name] = e.ValueFrom
	}
	if len(envs) != 4 || got["LOG_LEVEL"] != "configmap:checkout-env" || got["PORT"] != "configmap:checkout-env" || got["S_REGION"] != "configmap:shared" {
		t.Errorf("逐条：%+v", envs)
	}
}

// 新版 Agent：它调用谁以调用方记的为准，被调方另一格；被调方没起来（没有它的段）时照样列出并说明；
// 认不出的对端只给个数。被调方的详情页「谁调用它」也列出（这段时间它自己没有段）
func TestServiceDetail_CallerSide(t *testing.T) {
	now := time.Now()
	snap := &cluster.ClusterSnapshot{
		FetchedAt: now,
		Services:  []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}, {Summary: cluster.ServiceSummary{Namespace: "shop", Name: "auth"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices:      []apm.APMService{{Name: "gateway", Namespace: "shop", RPS: 2, SuccessRate: 1}, {Name: "auth", Namespace: "shop", RPS: 2, SuccessRate: 1}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout", LastSeen: now.Add(-time.Hour)}},
			APMTopology: &apm.Topology{
				Nodes:      []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}, {Id: "shop/auth", Name: "auth", Namespace: "shop", Type: "service"}},
				Edges:      []apm.TopologyEdge{{Source: "shop/gateway", Target: "shop/auth", CallCount: 100, RPS: 1, P95Ms: 8, ErrorRate: 0}},
				CallerSide: true,
				CallerEdges: []apm.CallerEdge{
					{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 60, Errors: 60, RPS: 0.6, P95Ms: 10004, DurationNs: 6e11, TimeSharePct: 70},
					{Namespace: "shop", Service: "gateway", PeerHost: "auth.shop.svc.cluster.local", PeerPort: "80", Calls: 100, Errors: 0, RPS: 1, P95Ms: 9, DurationNs: 9e8, TimeSharePct: 3},
					{Namespace: "shop", Service: "gateway", PeerHost: "api.example.com", Calls: 8, Errors: 2},
				},
			},
		},
	}
	d := serviceDetail(snap, "c1", "shop", "gateway", nil, nil)
	if d == nil || len(d.Callees) != 2 {
		t.Fatalf("它调用谁：%+v", d)
	}
	down := d.Callees[0]
	if down.Name != "checkout" || down.Basis != model.CallBasisCaller || down.ErrorPct != 100 || down.P95Ms != 10004 ||
		down.CalleeCalls == nil || *down.CalleeCalls != 0 || down.CalleeErrorPct != nil || down.Mismatch != model.CallMismatchNotReached {
		t.Errorf("被调方没起来：%+v", down)
	}
	ok := d.Callees[1]
	if ok.Name != "auth" || ok.CalleeCalls == nil || *ok.CalleeCalls != 100 || ok.CalleeP95Ms == nil || *ok.CalleeP95Ms != 8 || ok.Mismatch != "" {
		t.Errorf("两边一致：%+v", ok)
	}
	if u := d.CalleesUnresolved; u.Peers != 1 || u.Calls != 8 || u.ErrorPct != 25 {
		t.Errorf("认不出的对端：%+v", u)
	}
	callee := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if callee == nil || len(callee.Callers) != 1 || callee.Callers[0].Name != "gateway" || callee.Callers[0].ErrorPct != 100 {
		t.Errorf("被调方的页面上谁调用它：%+v", callee)
	}
}

// sidecar 的镜像与资源量也列出来（排在主容器后面、标明是 sidecar），它引用的 ConfigMap 也算「配置来自」
func TestServiceDetail_Sidecars(t *testing.T) {
	replicas := int32(1)
	snap := &cluster.ClusterSnapshot{
		StatefulSets: []cluster.StatefulSet{{
			Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "checkout", Replicas: 1, Ready: 1},
			Spec:    cluster.StatefulSetSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{
				Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v2"}},
				Sidecars: []cluster.ContainerDetail{{Name: "store", Image: "store:v1", Requests: map[string]string{"cpu": "300m"}, Limits: map[string]string{"memory": "4Gi"},
					Envs: []cluster.EnvVar{{Name: "MODE", ValueFrom: "configmap:store-env"}}}},
			},
		}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 1}}},
	}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if d == nil || d.Workload == nil {
		t.Fatal("应当认出工作负载")
	}
	w := d.Workload
	if len(w.Containers) != 2 || w.Containers[0].Name != "app" || w.Containers[0].Sidecar {
		t.Fatalf("主容器在前：%+v", w.Containers)
	}
	if c := w.Containers[1]; c.Name != "store" || !c.Sidecar || c.Image != "store:v1" || c.CPURequest != "300m" || c.MemoryLimit != "4Gi" || len(c.Envs) != 1 {
		t.Errorf("sidecar：%+v", c)
	}
	if len(w.ConfigMaps) != 1 || w.ConfigMaps[0] != "store-env" {
		t.Errorf("sidecar 引用的 ConfigMap：%v", w.ConfigMaps)
	}
}
