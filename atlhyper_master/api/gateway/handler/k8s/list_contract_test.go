package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// listStub 只实现列表用到的查询，其余方法不会被调用
type listStub struct {
	service.Query
	snap *cluster.ClusterSnapshot
}

func (s listStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}
func (s listStub) GetPods(context.Context, string, model.PodQueryOpts) ([]cluster.Pod, error) {
	return s.snap.Pods, nil
}
func (s listStub) LatestChangeAt(context.Context, string, string) (map[string]time.Time, error) {
	return map[string]time.Time{}, nil
}

// 每个资源列表接口与它对应的采集器类别
var listKinds = []struct{ path, staleKind string }{
	{"/api/v2/pods", cluster.StaleKindPods},
	{"/api/v2/deployments", cluster.StaleKindDeployments},
	{"/api/v2/statefulsets", cluster.StaleKindStatefulSets},
	{"/api/v2/daemonsets", cluster.StaleKindDaemonSets},
	{"/api/v2/jobs", cluster.StaleKindJobs},
	{"/api/v2/cronjobs", cluster.StaleKindCronJobs},
	{"/api/v2/hpas", cluster.StaleKindHPAs},
	{"/api/v2/services", cluster.StaleKindServices},
	{"/api/v2/ingresses", cluster.StaleKindIngresses},
	{"/api/v2/httproutes", cluster.StaleKindHTTPRoutes},
	{"/api/v2/gateways", cluster.StaleKindGateways},
	{"/api/v2/network-policies", cluster.StaleKindNetworkPolicies},
	{"/api/v2/pvs", cluster.StaleKindPersistentVolumes},
	{"/api/v2/pvcs", cluster.StaleKindPersistentVolumeClaims},
	{"/api/v2/configmaps", cluster.StaleKindConfigMaps},
	{"/api/v2/secrets", cluster.StaleKindSecrets},
	{"/api/v2/service-accounts", cluster.StaleKindServiceAccounts},
	{"/api/v2/resource-quotas", cluster.StaleKindResourceQuotas},
	{"/api/v2/limit-ranges", cluster.StaleKindLimitRanges},
	{"/api/v2/namespaces", cluster.StaleKindNamespaces},
}

func listOf(svc service.Query, staleKind string) http.HandlerFunc {
	switch staleKind {
	case cluster.StaleKindPods:
		return NewPodHandler(svc).List
	case cluster.StaleKindNamespaces:
		return NewNamespaceHandler(svc).List
	}
	return ListHandler(svc, staleKind)
}

// 登记了的类都在上面核对的范围里：新登记一类要把它的路径写进 listKinds
func TestKindLists_AllChecked(t *testing.T) {
	checked := map[string]bool{}
	for _, k := range listKinds {
		checked[k.staleKind] = true
	}
	for kind := range kindLists {
		if !checked[kind] {
			t.Errorf("%s 登记了列表，listKinds 里没有", kind)
		}
	}
}

func listBody(t *testing.T, h http.HandlerFunc, path string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s：%d %s", path, rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

// 每一类列表：输入填满时响应与规格逐项一致；输入为空时 data 是空数组仍合规
func TestK8sLists_MatchSpec(t *testing.T) {
	full := oneOfEachKind()
	for _, k := range listKinds {
		contract.AssertResponse(t, http.MethodGet, k.path, http.StatusOK, listBody(t, listOf(listStub{snap: full}, k.staleKind), k.path))
		contract.AssertValid(t, http.MethodGet, k.path, http.StatusOK, listBody(t, listOf(listStub{snap: &cluster.ClusterSnapshot{}}, k.staleKind), k.path))
	}
}

// oneOfEachKind 每一类各一个、字段全部填满的快照
func oneOfEachKind() *cluster.ClusterSnapshot {
	s := &cluster.ClusterSnapshot{
		Deployments: make([]cluster.Deployment, 1), StatefulSets: make([]cluster.StatefulSet, 1), DaemonSets: make([]cluster.DaemonSet, 1),
		Jobs: make([]cluster.Job, 1), CronJobs: make([]cluster.CronJob, 1), Pods: make([]cluster.Pod, 1), HPAs: make([]cluster.HorizontalPodAutoscaler, 1),
		Services: make([]cluster.Service, 1), Ingresses: make([]cluster.Ingress, 1), HTTPRoutes: make([]cluster.HTTPRoute, 1), Gateways: make([]cluster.Gateway, 1),
		NetworkPolicies: make([]cluster.NetworkPolicy, 1), PersistentVolumes: make([]cluster.PersistentVolume, 1), PersistentVolumeClaims: make([]cluster.PersistentVolumeClaim, 1),
		ConfigMaps: make([]cluster.ConfigMap, 1), Secrets: make([]cluster.Secret, 1), ServiceAccounts: make([]cluster.ServiceAccount, 1),
		ResourceQuotas: make([]cluster.ResourceQuota, 1), LimitRanges: make([]cluster.LimitRange, 1), Namespaces: make([]cluster.Namespace, 1),
	}
	for _, p := range []any{&s.Deployments[0], &s.StatefulSets[0], &s.DaemonSets[0], &s.Jobs[0], &s.CronJobs[0], &s.Pods[0], &s.HPAs[0],
		&s.Services[0], &s.Ingresses[0], &s.HTTPRoutes[0], &s.Gateways[0], &s.NetworkPolicies[0], &s.PersistentVolumes[0], &s.PersistentVolumeClaims[0],
		&s.ConfigMaps[0], &s.Secrets[0], &s.ServiceAccounts[0], &s.ResourceQuotas[0], &s.LimitRanges[0], &s.Namespaces[0]} {
		contract.Fill(p)
	}
	// Pod 的 statusReason 要有容器故障才出现
	s.Pods[0].Containers[0].State, s.Pods[0].Containers[0].StateReason = "waiting", "CrashLoopBackOff"
	// CronJob 的「上一次」要有它创建的 Job 才出现
	s.Jobs[0].OwnerKind, s.Jobs[0].OwnerName, s.Jobs[0].Namespace = "CronJob", s.CronJobs[0].Name, s.CronJobs[0].Namespace
	return s
}

// 清单里不正常的在前（排的规则在 convert.TroubledFirst，这里看的是接口真的排了）
func TestK8sLists_TroubledFirst(t *testing.T) {
	deployment := func(name string, ready int32) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Name: name, Namespace: "shop", Replicas: 2, Ready: ready, Available: ready, Updated: 2}}
	}
	svc := listStub{snap: &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("fine", 2), deployment("bad", 0)}}}
	var body struct {
		Data []model.DeploymentItem `json:"data"`
	}
	if err := json.Unmarshal(listBody(t, ListHandler(svc, cluster.StaleKindDeployments), "/api/v2/deployments"), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Data[0].Name != "bad" {
		t.Errorf("不正常的没有排在前面：%+v", body.Data)
	}
}
