package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// detailStub 快照里每一类都没采到（每类最后一次采到的时刻各不相同），各类详情都找不到对象
type detailStub struct {
	*stubRouterSvc
	snap *cluster.ClusterSnapshot
}

func (s detailStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

func (detailStub) GetDeploymentDetail(context.Context, string, string, string) (*model.DeploymentDetail, error) {
	return nil, nil
}
func (detailStub) GetStatefulSetDetail(context.Context, string, string, string) (*model.StatefulSetDetail, error) {
	return nil, nil
}
func (detailStub) GetDaemonSetDetail(context.Context, string, string, string) (*model.DaemonSetDetail, error) {
	return nil, nil
}
func (detailStub) GetJobDetail(context.Context, string, string, string) (*model.JobDetail, error) {
	return nil, nil
}
func (detailStub) GetCronJobDetail(context.Context, string, string, string) (*model.CronJobDetail, error) {
	return nil, nil
}
func (detailStub) GetPodDetail(context.Context, string, string, string) (*model.PodDetail, error) {
	return nil, nil
}
func (detailStub) GetK8sServiceDetail(context.Context, string, string, string) (*model.K8sServiceDetail, error) {
	return nil, nil
}
func (detailStub) GetIngressDetail(context.Context, string, string, string) (*model.IngressDetail, error) {
	return nil, nil
}
func (detailStub) GetNetworkPolicyDetail(context.Context, string, string, string) (*model.NetworkPolicyDetail, error) {
	return nil, nil
}
func (detailStub) GetPVDetail(context.Context, string, string, string) (*model.PVDetail, error) {
	return nil, nil
}
func (detailStub) GetPVCDetail(context.Context, string, string, string) (*model.PVCDetail, error) {
	return nil, nil
}
func (detailStub) GetConfigMapDetail(context.Context, string, string, string) (*model.ConfigMapDetail, error) {
	return nil, nil
}
func (detailStub) GetSecretDetail(context.Context, string, string, string) (*model.SecretDetail, error) {
	return nil, nil
}
func (detailStub) GetServiceAccountDetail(context.Context, string, string, string) (*model.ServiceAccountDetail, error) {
	return nil, nil
}
func (detailStub) GetResourceQuotaDetail(context.Context, string, string, string) (*model.ResourceQuotaDetail, error) {
	return nil, nil
}
func (detailStub) GetLimitRangeDetail(context.Context, string, string, string) (*model.LimitRangeDetail, error) {
	return nil, nil
}
func (detailStub) GetNamespaceDetail(context.Context, string, string, string) (*model.NamespaceDetail, error) {
	return nil, nil
}

// 17 个详情接口各自接的是自己那一类的采集情况：每类最后一次采到的时刻不同，没采到时 404 not_collected 带的时刻得是自己那一类的
func TestDetailRoutes_EachUsesItsOwnKind(t *testing.T) {
	routes := map[string]string{
		"/api/v2/deployments/detail":      cluster.StaleKindDeployments,
		"/api/v2/statefulsets/detail":     cluster.StaleKindStatefulSets,
		"/api/v2/daemonsets/detail":       cluster.StaleKindDaemonSets,
		"/api/v2/jobs/detail":             cluster.StaleKindJobs,
		"/api/v2/cronjobs/detail":         cluster.StaleKindCronJobs,
		"/api/v2/pods/detail":             cluster.StaleKindPods,
		"/api/v2/services/detail":         cluster.StaleKindServices,
		"/api/v2/ingresses/detail":        cluster.StaleKindIngresses,
		"/api/v2/network-policies/detail": cluster.StaleKindNetworkPolicies,
		"/api/v2/pvs/detail":              cluster.StaleKindPersistentVolumes,
		"/api/v2/pvcs/detail":             cluster.StaleKindPersistentVolumeClaims,
		"/api/v2/configmaps/detail":       cluster.StaleKindConfigMaps,
		"/api/v2/secrets/detail":          cluster.StaleKindSecrets,
		"/api/v2/service-accounts/detail": cluster.StaleKindServiceAccounts,
		"/api/v2/resource-quotas/detail":  cluster.StaleKindResourceQuotas,
		"/api/v2/limit-ranges/detail":     cluster.StaleKindLimitRanges,
		"/api/v2/namespaces/detail":       cluster.StaleKindNamespaces,
	}
	fetched := time.Now().UTC().Truncate(time.Second)
	snap := &cluster.ClusterSnapshot{FetchedAt: fetched}
	lastOf := map[string]time.Time{}
	i := 0
	for _, kind := range routes {
		i++
		lastOf[kind] = fetched.Add(-time.Duration(i) * time.Minute)
		snap.StaleKinds = append(snap.StaleKinds, cluster.StaleKind{Kind: kind, LastSuccessAt: lastOf[kind], Unavailable: true})
	}
	base, _, _ := testRouterWithStub(t)
	svc := detailStub{stubRouterSvc: base.service.(*stubRouterSvc), snap: snap}
	h := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc.stubRouterSvc}).Handler()

	for path, kind := range routes {
		req := httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1&namespace=default&name=x", nil)
		req.Header.Set("Authorization", testBearer(4))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var got struct {
			Code       string `json:"code"`
			Collection struct {
				State         string  `json:"state"`
				LastSuccessAt *string `json:"lastSuccessAt"`
			} `json:"collection"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		want := lastOf[kind].Format(time.RFC3339)
		if rec.Code != http.StatusNotFound || got.Code != "not_collected" || got.Collection.State != "not_collected" ||
			got.Collection.LastSuccessAt == nil || *got.Collection.LastSuccessAt != want {
			t.Errorf("%s：%d %s，要 not_collected、%s（%s）", path, rec.Code, rec.Body, want, kind)
		}
	}
}
