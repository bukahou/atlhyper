package convert

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func configSnap() *cluster.ClusterSnapshot {
	tpl := func(sa string, volumes []cluster.VolumeSpec, envFrom string) cluster.PodTemplate {
		return cluster.PodTemplate{ServiceAccountName: sa, Volumes: volumes, Containers: []cluster.ContainerDetail{{Name: "app", Envs: []cluster.EnvVar{{Name: "X", ValueFrom: envFrom}}}}}
	}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "shop"}, Template: tpl("", nil, "configmap:app-config")},
			{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}, Template: tpl("web-sa", []cluster.VolumeSpec{{Type: "Secret", Source: "db-auth"}}, "")},
		},
		StatefulSets:    []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "db", Namespace: "shop"}, Template: tpl("", []cluster.VolumeSpec{{Type: "ConfigMap", Source: "app-config"}}, "secret:db-auth/password")}},
		ServiceAccounts: []cluster.ServiceAccount{{Name: "puller", Namespace: "shop", ImagePullSecretNames: []string{"db-auth"}}},
		Ingresses:       []cluster.Ingress{{Summary: cluster.IngressSummary{Name: "site", Namespace: "shop"}, Spec: cluster.IngressSpec{TLS: []cluster.IngressTLS{{SecretName: "db-auth"}}}}},
		Pods:            []cluster.Pod{{Summary: cluster.PodSummary{Name: "p", Namespace: "shop"}, Status: cluster.PodStatus{Phase: "Failed"}}, {Summary: cluster.PodSummary{Name: "q", Namespace: "other"}, Status: cluster.PodStatus{Phase: "Failed"}}},
		ConfigMaps:      []cluster.ConfigMap{{CommonMeta: model_v3.CommonMeta{Name: "app-config", Namespace: "shop"}, DataKeys: []string{"b", "a"}}},
		ResourceQuotas:  []cluster.ResourceQuota{{Name: "q", Namespace: "shop", Hard: map[string]string{"pods": "10"}, Used: map[string]string{"pods": "9"}}},
	}
}


func TestConfigMapAndSecretDetail_UsedBy(t *testing.T) {
	snap := configSnap()
	cm := ConfigMapDetail(&snap.ConfigMaps[0], snap, nil)
	if len(cm.UsedBy) != 2 || cm.UsedBy[0].Name != "api" || cm.UsedBy[1].Kind != "statefulset" || cm.Keys[0] != "a" {
		t.Errorf("ConfigMap %+v", cm)
	}
	sec := SecretDetail(&cluster.Secret{CommonMeta: model_v3.CommonMeta{Name: "db-auth", Namespace: "shop"}, Type: "Opaque"}, snap, nil)
	var kinds []string
	for _, r := range sec.UsedBy {
		kinds = append(kinds, r.Kind+"/"+r.Name)
	}
	if len(sec.UsedBy) != 4 {
		t.Errorf("Secret 谁在用：%v", kinds)
	}
}

func TestServiceAccountDetail_DefaultUsers(t *testing.T) {
	snap := configSnap()
	got := ServiceAccountDetail(&cluster.ServiceAccount{Name: "default", Namespace: "shop"}, snap)
	if len(got.UsedBy) != 2 {
		t.Errorf("没写的用 default：%+v", got.UsedBy)
	}
}

func TestLimitRangeAndNamespaceDetail(t *testing.T) {
	lr := LimitRangeDetail(&cluster.LimitRange{Items: []cluster.LimitRangeItem{{Type: "Container", Default: map[string]string{"memory": "512Mi", "cpu": "500m"}, Max: map[string]string{"cpu": "2"}}}})
	if g := lr.Groups[0]; g.Type != "Container" || len(g.Limits) != 2 || g.Limits[0].Resource != "cpu" || g.Limits[0].Max != "2" || g.Limits[1].Default != "512Mi" {
		t.Errorf("LimitRange %+v", lr)
	}
	snap := configSnap()
	ns := NamespaceDetail(&cluster.Namespace{Summary: cluster.NamespaceSummary{Name: "shop"}, Status: cluster.NamespaceStatus{Phase: "Active"}}, snap)
	counts := map[string]string{}
	for _, c := range ns.Counts {
		a := "null"
		if c.Abnormal != nil {
			a = string(rune('0' + *c.Abnormal))
		}
		counts[c.Kind] = string(rune('0'+c.Count)) + "/" + a
	}
	if counts["pod"] != "1/1" || counts["deployment"] != "2/0" || counts["configmap"] != "1/null" {
		t.Errorf("里面有什么 %v", counts)
	}
	if len(ns.Quotas) != 1 || ns.Quotas[0].Status.Code != "near_limit" || ns.Quotas[0].Top == nil {
		t.Errorf("配额 %+v", ns.Quotas)
	}
}
