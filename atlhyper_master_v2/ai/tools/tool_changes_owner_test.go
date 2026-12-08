package tools

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"

	"AtlHyper/atlhyper_master_v2/model"
)

// keyedChangesReader 按对象键 / 命名空间各回各的变更，记下每次查询
type keyedChangesReader struct {
	byKey       map[string][]model.ChangeItem
	byNamespace map[string][]model.ChangeItem
	queries     []model.ChangeListQuery
}

func (f *keyedChangesReader) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.queries = append(f.queries, q)
	var items []model.ChangeItem
	switch {
	case q.EntityKey != "":
		items = f.byKey[q.EntityKey]
	case q.Namespace != "":
		items = f.byNamespace[q.Namespace]
	}
	if items == nil {
		items = []model.ChangeItem{}
	}
	return &model.ChangeListResponse{Items: items, Total: int64(len(items))}, nil
}

func (f *keyedChangesReader) queriedKeys() []string {
	var out []string
	for _, q := range f.queries {
		if q.EntityKey != "" {
			out = append(out, q.EntityKey)
		}
	}
	return out
}

func ownerSnapshot() *cluster.ClusterSnapshot {
	pod := func(name, kind, owner string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: kind, OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		Pods:         []cluster.Pod{pod("cache-0", "StatefulSet", "cache"), pod("store-0", "StoreCluster", "store-0")},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "cache"}}},
		Deployments:  []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "api"}}},
		ReplicaSets:  []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "x"}}},
	}
}

var ownerNow = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

// 属主是 StatefulSet 的 Pod：按属主链查到 StatefulSet 的发布（不只查 Pod 自己）
func TestListChanges_PodOwnedByStatefulSet(t *testing.T) {
	r := &keyedChangesReader{byKey: map[string][]model.ChangeItem{
		"shop/statefulset/cache": {{At: "2026-12-08T02:40:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/statefulset/cache"}, Detail: []byte(`{"resourcesChanged":true}`)}},
	}}
	out, err := listChanges(context.Background(), r, ownerSnapshot(), "c1", changesParams{Entity: "shop/pod/cache-0", SinceMinutes: 60}, ownerNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.queriedKeys(); !slices.Contains(got, "shop/statefulset/cache") || !slices.Contains(got, "shop/pod/cache-0") {
		t.Errorf("要按属主链查 Pod 与 StatefulSet：%v", got)
	}
	for _, want := range []string{"StatefulSet shop/cache", "改了资源申请或上限"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺 %q：\n%s", want, out)
		}
	}
	if strings.Contains(out, "没有变更") || strings.Contains(out, "Deployment") {
		t.Errorf("查到了就不该说没有，也不该出现 Deployment：\n%s", out)
	}

	// 都没查到：说的是 Pod 与它真实的属主，不是 Deployment
	empty := &keyedChangesReader{}
	out, _ = listChanges(context.Background(), empty, ownerSnapshot(), "c1", changesParams{Entity: "shop/pod/cache-0", SinceMinutes: 60}, ownerNow, nil)
	if !strings.Contains(out, "没有变更") || !strings.Contains(out, "StatefulSet shop/cache") || strings.Contains(out, "Deployment") {
		t.Errorf("都没查到时写明查了 Pod 与 StatefulSet：\n%s", out)
	}
}

// 属主是自定义资源：如实说 AtlHyper 不记录这种对象的变更（不是「没有变更」），并列出同命名空间这段时间的其他变更
func TestListChanges_PodOwnedByCustomResource(t *testing.T) {
	r := &keyedChangesReader{byNamespace: map[string][]model.ChangeItem{
		"shop": {{At: "2026-12-08T02:50:00Z", Kind: "config_changed", Entity: model.ChangeEntity{Key: "shop/configmap/app"}, Detail: []byte(`{"kind":"configmap"}`)}},
	}}
	out, err := listChanges(context.Background(), r, ownerSnapshot(), "c1", changesParams{Entity: "shop/pod/store-0", SinceMinutes: 60}, ownerNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"StoreCluster shop/store-0", "自定义资源", "AtlHyper 不记录这种对象的变更", "同命名空间", "ConfigMap shop/app · 内容改了"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺 %q：\n%s", want, out)
		}
	}
	for _, bad := range []string{"没有变更", "Deployment"} {
		if strings.Contains(out, bad) {
			t.Errorf("不该出现 %q：\n%s", bad, out)
		}
	}

	// 同命名空间这段时间也没有：仍不说「没有变更」，说没记到别的变更
	out, _ = listChanges(context.Background(), &keyedChangesReader{}, ownerSnapshot(), "c1", changesParams{Entity: "shop/pod/store-0", SinceMinutes: 60}, ownerNow, nil)
	if !strings.Contains(out, "AtlHyper 不记录这种对象的变更") || strings.Contains(out, "没有变更") || strings.Contains(out, "Deployment") {
		t.Errorf("同命名空间也没记到时：\n%s", out)
	}
}

// 模型按 Deployment 查一个其实是 Pod 的名字（集群里没有这个 Deployment）：说清它不是 Deployment、按 Pod 的属主查，⛔ 不说「Deployment … 没有变更」
func TestListChanges_WrongKindRedirectsToPodOwner(t *testing.T) {
	r := &keyedChangesReader{}
	out, err := listChanges(context.Background(), r, ownerSnapshot(), "c1", changesParams{Entity: "shop/deployment/store-0", SinceMinutes: 60}, ownerNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"没有 Deployment shop/store-0", "Pod", "StoreCluster shop/store-0", "AtlHyper 不记录这种对象的变更"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺 %q：\n%s", want, out)
		}
	}
	if strings.Contains(out, "没有变更") {
		t.Errorf("不该说没有变更：\n%s", out)
	}

	// 集群里没有这个 Deployment、也没有同名的 Pod：照查（可能已删掉），没查到时写明集群里现在没有它
	out, _ = listChanges(context.Background(), &keyedChangesReader{}, ownerSnapshot(), "c1", changesParams{Entity: "shop/deployment/gone", SinceMinutes: 60}, ownerNow, nil)
	if !strings.Contains(out, "集群里现在没有 Deployment shop/gone") {
		t.Errorf("没有这个对象时写明：\n%s", out)
	}

	// 真有这个 Deployment：照旧
	out, _ = listChanges(context.Background(), &keyedChangesReader{}, ownerSnapshot(), "c1", changesParams{Entity: "shop/deployment/api", SinceMinutes: 60}, ownerNow, nil)
	if out != "Deployment shop/api 最近 60 分钟没有变更" {
		t.Errorf("真有的对象照旧：%q", out)
	}
}

// AtlHyper 不记录变更的对象类型（自定义资源）：如实说，并列出同命名空间这段时间的其他变更
func TestListChanges_UnrecordedType(t *testing.T) {
	out, err := listChanges(context.Background(), &keyedChangesReader{}, ownerSnapshot(), "c1", changesParams{Entity: "shop/storecluster/store-0", SinceMinutes: 60}, ownerNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "AtlHyper 不记录这种对象的变更") || strings.Contains(out, "没有变更") {
		t.Errorf("不记录的类型：\n%s", out)
	}
}
