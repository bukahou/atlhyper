package k8s

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestArgoAppOf(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "shop-dev", "namespace": "argocd"},
		"spec": map[string]any{
			"source": map[string]any{"repoURL": "https://git.example.com/infra.git", "path": "apps/shop/dev", "targetRevision": "main"},
			"syncPolicy": map[string]any{"automated": map[string]any{"selfHeal": true, "prune": true},
				"syncOptions": []any{"ServerSideApply=true", "RespectIgnoreDifferences=true"}},
			"ignoreDifferences": []any{
				map[string]any{"group": "apps", "kind": "Deployment", "jsonPointers": []any{"/spec/replicas"}},
				map[string]any{"group": "apps", "kind": "Deployment", "jqPathExpressions": []any{".spec.template"}},
			},
		},
	}}
	if a := argoAppOf(u); !a.AutoSync || !a.SelfHeal || a.Path != "apps/shop/dev" || a.Name != "shop-dev" || !a.RespectIgnoreDifferences ||
		len(a.Ignored) != 1 || a.Ignored[0].JSONPointers[0] != "/spec/replicas" {
		t.Errorf("自动同步 + 自动纠偏 + 忽略副本数（jq 写法不认）：%+v", a)
	}
	manual := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "shop", "namespace": "argocd"},
		"spec":     map[string]any{"sources": []any{map[string]any{"repoURL": "https://git.example.com/infra.git", "path": "apps/shop/prod"}}},
	}}
	if a := argoAppOf(manual); a.AutoSync || a.SelfHeal || a.Path != "apps/shop/prod" {
		t.Errorf("手动同步、多来源取第一个：%+v", a)
	}
	empty := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "x", "namespace": "argocd"},
		"spec":     map[string]any{"syncPolicy": map[string]any{"automated": map[string]any{}}},
	}}
	if a := argoAppOf(empty); !a.AutoSync || a.SelfHeal {
		t.Errorf("开了自动同步、没开纠偏：%+v", a)
	}
}

func TestArgoSyncsOf(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "shop-dev", "namespace": "argocd"},
		"status": map[string]any{
			"history": []any{
				map[string]any{"deployStartedAt": "2026-01-01T00:00:00Z", "deployedAt": "2026-01-01T00:00:02Z", "revision": "aaa", "initiatedBy": map[string]any{"automated": true}},
				map[string]any{"deployedAt": "2026-01-01T01:00:00Z", "revisions": []any{"bbb"}, "initiatedBy": map[string]any{"username": "someone"}},
			},
			"operationState": map[string]any{
				"startedAt": "2026-01-01T02:00:00Z", "phase": "Running",
				"operation":  map[string]any{"initiatedBy": map[string]any{"automated": true}},
				"syncResult": map[string]any{"revision": "ccc"},
			},
		},
	}}
	got := argoSyncsOf(u)
	if len(got) != 3 {
		t.Fatalf("同步次数 %d", len(got))
	}
	if !got[0].Automated || got[0].Revision != "aaa" || got[0].InitiatedBy != "" || !got[0].StartedAt.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("第一次 %+v", got[0])
	}
	if got[1].Automated || got[1].InitiatedBy != "someone" || got[1].Revision != "bbb" || !got[1].StartedAt.Equal(*got[1].FinishedAt) {
		t.Errorf("没有开始时刻时按完成时刻、多来源取第一个 revision：%+v", got[1])
	}
	if got[2].FinishedAt != nil || got[2].Revision != "ccc" || !got[2].Automated {
		t.Errorf("正在进行的同步 %+v", got[2])
	}
	// operationState 与历史里最后一次是同一次时不重复
	u.Object["status"].(map[string]any)["operationState"] = map[string]any{"startedAt": "2026-01-01T01:00:00Z", "finishedAt": "2026-01-01T01:00:00Z"}
	if got := argoSyncsOf(u); len(got) != 2 {
		t.Errorf("同一次同步不该重复：%d", len(got))
	}
}
