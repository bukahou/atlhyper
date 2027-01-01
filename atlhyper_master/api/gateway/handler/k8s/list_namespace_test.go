package k8s

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// 登记的每一类：不给命名空间是全部，给了只有那个命名空间的；集群级的 PV 不按命名空间挑
func TestKindLists_Namespace(t *testing.T) {
	total := func(kind, query string) int {
		rec := httptest.NewRecorder()
		ListHandler(listStub{snap: threeOfEachKind()}, kind)(rec, httptest.NewRequest(http.MethodGet, "/?cluster_id=c1"+query, nil))
		var got listWithCollection
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Data) != got.Total {
			t.Errorf("%s：%d %s", kind, rec.Code, rec.Body)
		}
		return got.Total
	}
	for kind := range kindLists {
		inDefault, inOther := 2, 0
		if kind == cluster.StaleKindPersistentVolumes {
			inDefault, inOther = 3, 3
		}
		if all, def, other := total(kind, ""), total(kind, "&namespace=default"), total(kind, "&namespace=nowhere"); all != 3 || def != inDefault || other != inOther {
			t.Errorf("%s：全部 %d、default %d、没有这个命名空间 %d；要 3、%d、%d", kind, all, def, other, inDefault, inOther)
		}
	}
}

// 列表去掉不对外的几项时改的是另一份，快照里的还在（Master 判变更来源要用）
func TestKindLists_LeaveSnapshotAlone(t *testing.T) {
	snap := oneOfEachKind()
	for kind := range kindLists {
		listBody(t, ListHandler(listStub{snap: snap}, kind), "/")
	}
	if c, s := snap.ConfigMaps[0], snap.Secrets[0]; c.FieldManagers == nil || c.KeySizes == nil || c.BinaryKeys == nil || s.FieldManagers == nil {
		t.Errorf("快照里的被改了：%+v %+v", c, s)
	}
}

// threeOfEachKind 每一类 3 个（2 个在 default、1 个在 kube-system；PV 是集群级的，没有命名空间）
func threeOfEachKind() *cluster.ClusterSnapshot {
	oneRule := cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "shop.example.com", Paths: []cluster.IngressPath{{Path: "/"}}}}}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "deploy-1", Namespace: "default"}},
			{Summary: cluster.DeploymentSummary{Name: "deploy-2", Namespace: "kube-system"}},
			{Summary: cluster.DeploymentSummary{Name: "deploy-3", Namespace: "default"}},
		},
		ConfigMaps: []cluster.ConfigMap{
			{CommonMeta: kube.CommonMeta{Name: "cm-1", Namespace: "default"}},
			{CommonMeta: kube.CommonMeta{Name: "cm-2", Namespace: "kube-system"}},
			{CommonMeta: kube.CommonMeta{Name: "cm-3", Namespace: "default"}},
		},
		HPAs:              []cluster.HorizontalPodAutoscaler{{Name: "hpa-1", Namespace: "default"}, {Name: "hpa-2", Namespace: "kube-system"}, {Name: "hpa-3", Namespace: "default"}},
		HTTPRoutes:        []cluster.HTTPRoute{{Name: "route-1", Namespace: "default"}, {Name: "route-2", Namespace: "kube-system"}, {Name: "route-3", Namespace: "default"}},
		Gateways:          []cluster.Gateway{{Name: "gw-1", Namespace: "default"}, {Name: "gw-2", Namespace: "kube-system"}, {Name: "gw-3", Namespace: "default"}},
		PersistentVolumes: make([]cluster.PersistentVolume, 3),
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Name: "svc-1", Namespace: "default"}},
			{Summary: cluster.ServiceSummary{Name: "svc-2", Namespace: "kube-system"}},
			{Summary: cluster.ServiceSummary{Name: "svc-3", Namespace: "default"}},
		},
		Ingresses: []cluster.Ingress{
			{Summary: cluster.IngressSummary{Name: "ing-1", Namespace: "default"}, Spec: oneRule},
			{Summary: cluster.IngressSummary{Name: "ing-2", Namespace: "kube-system"}, Spec: oneRule},
			{Summary: cluster.IngressSummary{Name: "ing-3", Namespace: "default"}, Spec: oneRule},
		},
		DaemonSets: []cluster.DaemonSet{
			{Summary: cluster.DaemonSetSummary{Name: "ds-1", Namespace: "default"}},
			{Summary: cluster.DaemonSetSummary{Name: "ds-2", Namespace: "kube-system"}},
			{Summary: cluster.DaemonSetSummary{Name: "ds-3", Namespace: "default"}},
		},
		StatefulSets: []cluster.StatefulSet{
			{Summary: cluster.StatefulSetSummary{Name: "sts-1", Namespace: "default"}},
			{Summary: cluster.StatefulSetSummary{Name: "sts-2", Namespace: "kube-system"}},
			{Summary: cluster.StatefulSetSummary{Name: "sts-3", Namespace: "default"}},
		},
		Secrets: []cluster.Secret{
			{CommonMeta: kube.CommonMeta{Name: "sec-1", Namespace: "default"}},
			{CommonMeta: kube.CommonMeta{Name: "sec-2", Namespace: "kube-system"}},
			{CommonMeta: kube.CommonMeta{Name: "sec-3", Namespace: "default"}},
		},
		Jobs: []cluster.Job{
			{CommonMeta: kube.CommonMeta{Name: "job-1", Namespace: "default"}},
			{CommonMeta: kube.CommonMeta{Name: "job-2", Namespace: "kube-system"}},
			{CommonMeta: kube.CommonMeta{Name: "job-3", Namespace: "default"}},
		},
		CronJobs: []cluster.CronJob{
			{CommonMeta: kube.CommonMeta{Name: "cj-1", Namespace: "default"}},
			{CommonMeta: kube.CommonMeta{Name: "cj-2", Namespace: "kube-system"}},
			{CommonMeta: kube.CommonMeta{Name: "cj-3", Namespace: "default"}},
		},
		PersistentVolumeClaims: []cluster.PersistentVolumeClaim{
			{CommonMeta: kube.CommonMeta{Name: "pvc-1", Namespace: "default"}},
			{CommonMeta: kube.CommonMeta{Name: "pvc-2", Namespace: "kube-system"}},
			{CommonMeta: kube.CommonMeta{Name: "pvc-3", Namespace: "default"}},
		},
		NetworkPolicies: []cluster.NetworkPolicy{
			{Name: "np-1", Namespace: "default"},
			{Name: "np-2", Namespace: "kube-system"},
			{Name: "np-3", Namespace: "default"},
		},
		ResourceQuotas: []cluster.ResourceQuota{
			{Name: "rq-1", Namespace: "default"},
			{Name: "rq-2", Namespace: "kube-system"},
			{Name: "rq-3", Namespace: "default"},
		},
		LimitRanges: []cluster.LimitRange{
			{Name: "lr-1", Namespace: "default"},
			{Name: "lr-2", Namespace: "kube-system"},
			{Name: "lr-3", Namespace: "default"},
		},
		ServiceAccounts: []cluster.ServiceAccount{
			{Name: "sa-1", Namespace: "default"},
			{Name: "sa-2", Namespace: "kube-system"},
			{Name: "sa-3", Namespace: "default"},
		},
	}
}
