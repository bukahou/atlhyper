package k8s

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// 资源页列出的 Gateway：监听的端口与协议、允许的域名、引用的证书（只有名字）、挂了几条路由、状态是否正常
func TestGatewayObject(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	u := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "edge", "namespace": "infra"},
		"spec": map[string]any{
			"gatewayClassName": "example-class",
			"listeners": []any{
				map[string]any{"name": "http", "port": int64(80), "protocol": "HTTP"},
				map[string]any{"name": "https", "port": int64(443), "protocol": "HTTPS", "hostname": "*.example.com",
					"tls": map[string]any{"mode": "Terminate", "certificateRefs": []any{map[string]any{"name": "wildcard-tls"}, map[string]any{"name": "other-tls", "namespace": "certs"}}}},
			},
		},
		"status": map[string]any{
			"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "Programmed", "status": "True"}},
			"listeners": []any{
				map[string]any{"name": "http", "attachedRoutes": int64(2)},
				map[string]any{"name": "https", "attachedRoutes": int64(14)},
			},
		},
	}}
	u.SetCreationTimestamp(metav1.NewTime(created))
	got := gatewayObject(u)
	if got.Namespace != "infra" || got.Name != "edge" || got.ClassName != "example-class" || !got.CreatedAt.Equal(created) || got.AttachedRoutes != 16 {
		t.Fatalf("基本字段：%+v", got)
	}
	if len(got.Listeners) != 2 || got.Listeners[0].Port != 80 || got.Listeners[0].Protocol != "HTTP" || got.Listeners[0].Hostname != "" || got.Listeners[0].AttachedRoutes != 2 {
		t.Errorf("监听 http：%+v", got.Listeners)
	}
	l := got.Listeners[1]
	if l.Hostname != "*.example.com" || l.AttachedRoutes != 14 || len(l.Certificates) != 2 || l.Certificates[0] != "infra/wildcard-tls" || l.Certificates[1] != "certs/other-tls" {
		t.Errorf("监听 https（证书只有名字，没写命名空间的按 Gateway 自己的补）：%+v", l)
	}
	if got.Ready == nil || !*got.Ready {
		t.Errorf("Accepted 与 Programmed 都是 True：正常 %v", got.Ready)
	}

	u.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "Programmed", "status": "False"}}}
	if g := gatewayObject(u); g.Ready == nil || *g.Ready || g.AttachedRoutes != 0 {
		t.Errorf("Programmed 不是 True：不正常 %+v", g)
	}
	delete(u.Object, "status")
	if g := gatewayObject(u); g.Ready != nil {
		t.Errorf("还没有状态：不下结论 %v", g.Ready)
	}
}
