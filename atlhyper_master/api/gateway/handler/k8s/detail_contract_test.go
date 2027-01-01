package k8s

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// shapeOnlyKind 契约测试只核响应形状，采集类别取哪一类都一样
const shapeOnlyKind = cluster.StaleKindPods

// withSnapshot 快照已经有了
type withSnapshot struct{}

func (withSnapshot) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}

// 详情接口：输入填满时响应与规格逐项一致；参数缺了 400，对象不在 404 not_found
// relatedSample 关联资源那一节的采集情况：每个属性都有值（null 的那一面由列表的契约测试核）
func relatedSample() model.ListCollection {
	last, reason := "2026-01-02T03:04:05Z", cluster.CollectionReasonNoPermission
	return model.ListCollection{State: cluster.CollectionNotCollected, LastSuccessAt: &last, Reason: &reason}
}

func TestDetailHandlers_MatchSpec(t *testing.T) {
	samples := []any{model.StatusSuccess, model.ToneOK, relatedSample()}
	probe := func(p **model.DetailProbe) { (*p).Type = "http" }
	fixContainers := func(cs []model.DetailContainer) {
		for i := range cs {
			probe(&cs[i].Readiness)
			probe(&cs[i].Liveness)
		}
	}
	var dep model.DeploymentDetail
	contract.Fill(&dep, samples...)
	fixContainers(dep.Containers)
	var sts model.StatefulSetDetail
	contract.Fill(&sts, samples...)
	fixContainers(sts.Containers)
	var ds model.DaemonSetDetail
	contract.Fill(&ds, samples...)
	fixContainers(ds.Containers)
	var job model.JobDetail
	contract.Fill(&job, samples...)
	fixContainers(job.Containers)
	job.Result.Code = model.JobRunning
	var cj model.CronJobDetail
	contract.Fill(&cj, samples...)
	fixContainers(cj.Containers)
	cj.ConcurrencyPolicy = "forbid"
	cj.Runs[0].Result.Code = model.JobSucceeded
	var pod model.PodDetail
	contract.Fill(&pod, samples...)
	for i := range pod.Containers {
		probe(&pod.Containers[i].Readiness)
		probe(&pod.Containers[i].Liveness)
	}
	pod.Usage.MemoryTone = model.ToneWarn

	s := withSnapshot{}
	cases := []struct {
		path string
		h    http.HandlerFunc
	}{
		{"/api/v2/deployments/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.DeploymentDetail, error) { return &dep, nil })},
		{"/api/v2/statefulsets/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.StatefulSetDetail, error) { return &sts, nil })},
		{"/api/v2/daemonsets/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.DaemonSetDetail, error) { return &ds, nil })},
		{"/api/v2/jobs/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.JobDetail, error) { return &job, nil })},
		{"/api/v2/cronjobs/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.CronJobDetail, error) { return &cj, nil })},
		{"/api/v2/pods/detail", DetailHandler(s, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.PodDetail, error) { return &pod, nil })},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		c.h(rec, httptest.NewRequest(http.MethodGet, c.path+"?cluster_id=c1&namespace=ns&name=x", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		// valueHidden 只在没有 workload.env.read 时由中间件加上
		contract.AssertResponse(t, http.MethodGet, c.path, http.StatusOK, rec.Body.Bytes(), "data.containers[].envs[].valueHidden")
	}
}

func TestDetailHandler_ParamsAndNotFound(t *testing.T) {
	h := DetailHandler(withSnapshot{}, true, shapeOnlyKind, func(context.Context, string, string, string) (*model.PodDetail, error) { return nil, nil })
	for q, want := range map[string]int{"cluster_id=c1&name=x": http.StatusBadRequest, "cluster_id=c1&namespace=n&name=x": http.StatusNotFound} {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/api/v2/pods/detail?"+q, nil))
		if rec.Code != want {
			t.Errorf("%s：%d", q, rec.Code)
		}
	}
	// 集群级的类不要 namespace
	clusterScoped := DetailHandler(withSnapshot{}, false, shapeOnlyKind, func(_ context.Context, _, ns, _ string) (*model.PodDetail, error) {
		if ns != "" {
			t.Errorf("集群级对象的 namespace 应为空：%q", ns)
		}
		return nil, nil
	})
	rec := httptest.NewRecorder()
	clusterScoped(rec, httptest.NewRequest(http.MethodGet, "/x?cluster_id=c1&namespace=junk&name=pv-1", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("集群级：%d", rec.Code)
	}
}

func TestDetailHandlers_NetworkStorageConfig_MatchSpec(t *testing.T) {
	samples := []any{model.StatusSuccess, model.ToneOK, relatedSample()}
	var svc model.K8sServiceDetail
	contract.Fill(&svc, samples...)
	var ing model.IngressDetail
	contract.Fill(&ing, samples...)
	for i := range ing.Certs {
		ing.Certs[i].State = model.IngressCertExpiring
	}
	var np model.NetworkPolicyDetail
	contract.Fill(&np, samples...)
	np.Ingress, np.Egress = "listed", "deny_all"
	for _, rs := range [][]model.DetailPolicyRule{np.IngressRules, np.EgressRules} {
		for i := range rs {
			for j := range rs[i].Peers {
				rs[i].Peers[j].Type = "pods"
			}
		}
	}
	var pv model.PVDetail
	contract.Fill(&pv, samples...)
	var pvc model.PVCDetail
	contract.Fill(&pvc, samples...)
	var cm model.ConfigMapDetail
	contract.Fill(&cm, samples...)
	var sec model.SecretDetail
	contract.Fill(&sec, samples...)
	var sa model.ServiceAccountDetail
	contract.Fill(&sa, samples...)
	var rq model.ResourceQuotaDetail
	contract.Fill(&rq, samples...)
	var lr model.LimitRangeDetail
	contract.Fill(&lr, samples...)
	var ns model.NamespaceDetail
	contract.Fill(&ns, samples...)
	for i := range ns.Policies {
		ns.Policies[i].Ingress, ns.Policies[i].Egress = "not_managed", "listed"
	}
	for i := range ns.Counts {
		ns.Counts[i].Collection = model.ListCollection{State: "reused"}
	}
	for i := range ns.Quotas {
		ns.Quotas[i].Top.Tone = model.ToneWarn
	}
	ret := func(v any) func(context.Context, string, string, string) (*any, error) {
		return func(context.Context, string, string, string) (*any, error) { return &v, nil }
	}
	s := withSnapshot{}
	for i := range rq.Usage {
		rq.Usage[i].Tone = model.ToneCrit
	}
	cases := []struct {
		path       string
		namespaced bool
		v          any
	}{
		{"/api/v2/services/detail", true, svc}, {"/api/v2/ingresses/detail", true, ing}, {"/api/v2/network-policies/detail", true, np},
		{"/api/v2/pvs/detail", false, pv}, {"/api/v2/pvcs/detail", true, pvc}, {"/api/v2/configmaps/detail", true, cm},
		{"/api/v2/secrets/detail", true, sec}, {"/api/v2/service-accounts/detail", true, sa}, {"/api/v2/resource-quotas/detail", true, rq},
		{"/api/v2/limit-ranges/detail", true, lr}, {"/api/v2/namespaces/detail", false, ns},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		DetailHandler(s, c.namespaced, shapeOnlyKind, ret(c.v))(rec, httptest.NewRequest(http.MethodGet, c.path+"?cluster_id=c1&namespace=ns&name=x", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodGet, c.path, http.StatusOK, rec.Body.Bytes())
	}
}
