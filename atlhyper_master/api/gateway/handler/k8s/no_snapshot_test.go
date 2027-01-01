package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/model_v3/cluster"
)

// 还没有快照：其余查询不该被调到
type noSnapshotStub struct{ service.Query }

func (noSnapshotStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return nil, nil
}

// 集群还没上报快照时，清单不说「这一类还没有对象」，而是 404 + no_snapshot（规格里写着）
func TestK8sLists_NoSnapshot(t *testing.T) {
	s := noSnapshotStub{}
	for path, h := range map[string]http.HandlerFunc{
		"pods": NewPodHandler(s).List, "deployments": NewDeploymentHandler(s).List, "statefulsets": NewStatefulSetHandler(s).List,
		"daemonsets": NewDaemonSetHandler(s).List, "jobs": NewJobHandler(s).List, "cronjobs": NewCronJobHandler(s).List,
		"services": NewServiceHandler(s).List, "ingresses": NewIngressHandler(s).List, "pvs": NewPVHandler(s).List,
		"pvcs": NewPVCHandler(s).List, "network-policies": NewNetworkPolicyHandler(s).List, "resource-quotas": NewResourceQuotaHandler(s).List,
		"limit-ranges": NewLimitRangeHandler(s).List, "service-accounts": NewServiceAccountHandler(s).List, "configmaps": NewConfigMapHandler(s).List,
		"secrets": NewSecretHandler(s).List, "namespaces": NewNamespaceHandler(s).List,
	} {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/api/v2/"+path+"?cluster_id=c1", nil))
		var got struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusNotFound || got.Code != "no_snapshot" {
			t.Errorf("%s：%d %s", path, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/"+path, rec.Code, rec.Body.Bytes())
	}
}
