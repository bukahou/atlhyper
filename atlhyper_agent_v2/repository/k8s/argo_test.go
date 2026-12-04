package k8s

import (
	"testing"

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
