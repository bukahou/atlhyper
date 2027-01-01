package k8s

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// 资源页列出的 HTTPRoute：域名、挂在哪个 Gateway、转给哪些 Service（命名空间按规范补全）、几条规则、是否被接受
func TestHTTPRouteObject(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	u := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "web", "namespace": "shop"},
		"spec": map[string]any{
			"hostnames":  []any{"shop.example.com"},
			"parentRefs": []any{map[string]any{"name": "edge", "namespace": "infra"}, map[string]any{"name": "local"}},
			"rules": []any{
				map[string]any{"backendRefs": []any{map[string]any{"name": "web", "port": int64(8080)}}},
				map[string]any{"backendRefs": []any{map[string]any{"name": "api", "namespace": "core", "port": int64(80)}, map[string]any{"name": "web", "port": int64(8080)}}},
			},
		},
		"status": map[string]any{"parents": []any{
			map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}}},
			map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}}},
		}},
	}}
	u.SetCreationTimestamp(metav1.NewTime(created))
	got := httpRouteObject(u)
	if got.Namespace != "shop" || got.Name != "web" || got.Rules != 2 || !got.CreatedAt.Equal(created) {
		t.Fatalf("基本字段：%+v", got)
	}
	if len(got.Hostnames) != 1 || got.Hostnames[0] != "shop.example.com" {
		t.Errorf("域名：%v", got.Hostnames)
	}
	if len(got.Parents) != 2 || got.Parents[0] != "infra/edge" || got.Parents[1] != "shop/local" {
		t.Errorf("挂在哪个 Gateway（没写命名空间的按同一个补）：%v", got.Parents)
	}
	if len(got.Backends) != 2 || got.Backends[0] != "core/api:80" || got.Backends[1] != "shop/web:8080" {
		t.Errorf("后端去重、排序、补命名空间：%v", got.Backends)
	}
	if got.Accepted == nil || !*got.Accepted {
		t.Errorf("各 Gateway 都接受了：%v", got.Accepted)
	}

	// 还没有状态：不知道（nil）；有一个没接受：false
	delete(u.Object, "status")
	if httpRouteObject(u).Accepted != nil {
		t.Error("没有状态时为 nil")
	}
	u.Object["status"] = map[string]any{"parents": []any{map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "False"}}}}}
	if a := httpRouteObject(u).Accepted; a == nil || *a {
		t.Error("有一个没接受时为 false")
	}
}
