package convert

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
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
	cm := ConfigMapDetail(&snap.ConfigMaps[0], snap, nil, relatedNow)
	if len(cm.UsedBy) != 2 || cm.UsedBy[0].Name != "api" || cm.UsedBy[1].Kind != "statefulset" || cm.Keys[0] != "a" {
		t.Errorf("ConfigMap %+v", cm)
	}
	sec := SecretDetail(&cluster.Secret{CommonMeta: model_v3.CommonMeta{Name: "db-auth", Namespace: "shop"}, Type: "Opaque"}, snap, nil, relatedNow)
	var kinds []string
	for _, r := range sec.UsedBy {
		kinds = append(kinds, r.Kind+"/"+r.Name)
	}
	if len(sec.UsedBy) != 4 {
		t.Errorf("Secret 谁在用：%v", kinds)
	}
}

// 整份引入（envFrom）与合起来的卷引用的也算在用；是 AtlHyper 自己的写明内容不给看
func TestSecretDetail_WholeReferencesAndOwn(t *testing.T) {
	deploy := func(name string, tpl cluster.PodTemplate) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Name: name, Namespace: "ops"}, Template: tpl}
	}
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			deploy("whole", cluster.PodTemplate{Containers: []cluster.ContainerDetail{{EnvFrom: []cluster.EnvFromSource{{Kind: cluster.EnvFromSecret, Name: "keys"}, {Kind: cluster.EnvFromConfigMap, Name: "keys"}}}}}),
			deploy("mixed", cluster.PodTemplate{Volumes: []cluster.VolumeSpec{{Type: "Projected", Secrets: []string{"keys"}}}}),
		},
		Pods:       []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "ops"}, Containers: []cluster.PodContainerDetail{{Envs: []cluster.EnvVar{{Name: "AGENT_MASTER_TOKEN", ValueFrom: "secret:keys"}}}}}},
		Secrets:    []cluster.Secret{{CommonMeta: model_v3.CommonMeta{Name: "keys", Namespace: "ops"}, DataKeys: []string{"t"}}, {CommonMeta: model_v3.CommonMeta{Name: "app", Namespace: "ops"}, DataKeys: []string{"t"}}},
		ConfigMaps: []cluster.ConfigMap{{CommonMeta: model_v3.CommonMeta{Name: "keys", Namespace: "ops"}, DataKeys: []string{"MASTER_ADMIN_PASSWORD"}}, {CommonMeta: model_v3.CommonMeta{Name: "app", Namespace: "ops"}, DataKeys: []string{"MASTER_TIMEZONE"}}},
	}
	own, app := SecretDetail(&snap.Secrets[0], snap, nil, relatedNow), SecretDetail(&snap.Secrets[1], snap, nil, relatedNow)
	if len(own.UsedBy) != 2 || !own.ContentWithheld || len(own.Keys) != 1 || app.ContentWithheld {
		t.Errorf("Secret：%+v / %+v", own, app)
	}
	ownCM, appCM := ConfigMapDetail(&snap.ConfigMaps[0], snap, nil, relatedNow), ConfigMapDetail(&snap.ConfigMaps[1], snap, nil, relatedNow)
	if len(ownCM.UsedBy) != 1 || !ownCM.ContentWithheld || appCM.ContentWithheld {
		t.Errorf("ConfigMap：%+v / %+v", ownCM, appCM)
	}
}

func TestServiceAccountDetail_DefaultUsers(t *testing.T) {
	snap := configSnap()
	got := ServiceAccountDetail(&cluster.ServiceAccount{Name: "default", Namespace: "shop"}, snap, relatedNow)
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
	ns := NamespaceDetail(&cluster.Namespace{Summary: cluster.NamespaceSummary{Name: "shop"}, Status: cluster.NamespaceStatus{Phase: "Active"}}, snap, time.Now())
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

// 每个键多大（按键名排，二进制的标出来）；旧版 Agent 没报大小时不编，sizes 为空
func TestConfigMapDetail_KeySizes(t *testing.T) {
	src := &cluster.ConfigMap{CommonMeta: model_v3.CommonMeta{Name: "c", Namespace: "shop"}, DataKeys: []string{"b.yaml", "a.png", "empty"},
		BinaryKeys: []string{"a.png"}, KeySizes: map[string]int64{"b.yaml": 1200, "a.png": 4096, "empty": 0}}
	d := ConfigMapDetail(src, configSnap(), nil, relatedNow)
	want := []string{"a.png:4096:true", "b.yaml:1200:false", "empty:0:false"}
	if len(d.KeySizes) != 3 {
		t.Fatalf("每个键一行：%+v", d.KeySizes)
	}
	for i, k := range d.KeySizes {
		if got := fmt.Sprintf("%s:%d:%v", k.Key, k.Bytes, k.Binary); got != want[i] {
			t.Errorf("第 %d 行：%s，期望 %s", i, got, want[i])
		}
	}
	old := ConfigMapDetail(&cluster.ConfigMap{CommonMeta: model_v3.CommonMeta{Name: "c", Namespace: "shop"}, DataKeys: []string{"x"}}, configSnap(), nil, relatedNow)
	if old.KeySizes == nil || len(old.KeySizes) != 0 || len(old.Keys) != 1 {
		t.Errorf("旧版 Agent 没报大小：键照给、大小为空数组：%+v", old)
	}
}

// 命名空间抽屉「里面有什么」：每类带这一类这一轮的采集情况；没采到 / 沿用的类即使是 0 也列出（不能当成这个命名空间里没有），
// 这一轮采到且为 0 的照旧不列
func TestNamespaceDetail_Collection(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	last := fetched.Add(-time.Minute)
	snap := configSnap()
	snap.FetchedAt = fetched
	snap.Pods = nil
	snap.StaleKinds = []cluster.StaleKind{
		{Kind: cluster.StaleKindPods, LastSuccessAt: last, Unavailable: true},
		{Kind: cluster.StaleKindServices, LastSuccessAt: last},
	}
	ns := NamespaceDetail(&cluster.Namespace{Summary: cluster.NamespaceSummary{Name: "shop"}}, snap, fetched)
	got := map[string]model.NamespaceCount{}
	for _, c := range ns.Counts {
		got[c.Kind] = c
	}
	if p, ok := got["pod"]; !ok || p.Count != 0 || p.Collection.State != cluster.CollectionNotCollected || p.Collection.LastSuccessAt == nil {
		t.Errorf("Pod 没采到：要列出、标没采到：%+v（有没有 %v）", p, ok)
	}
	if s, ok := got["service"]; !ok || s.Collection.State != cluster.CollectionReused {
		t.Errorf("Service 沿用上次：要列出、标沿用：%+v（有没有 %v）", s, ok)
	}
	// 阳性对照：这一轮采到的照旧（有的列出、标采到；为 0 的不列）
	if d := got["deployment"]; d.Count != 2 || d.Collection.State != cluster.CollectionCollected {
		t.Errorf("deployment：%+v", d)
	}
	if _, ok := got["limitrange"]; ok {
		t.Errorf("这一轮采到且为 0 的不列：%+v", got["limitrange"])
	}
}
