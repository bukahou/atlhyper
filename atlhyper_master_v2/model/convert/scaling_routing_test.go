package convert

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// Gateway 列表项：监听、允许的域名与证书的名字（去重）、挂了几条路由、状态（正常 / 不正常 / 还没有状态）
func TestGatewayItem(t *testing.T) {
	yes := true
	src := cluster.Gateway{Namespace: "infra", Name: "edge", ClassName: "example-class", AttachedRoutes: 3, Ready: &yes, CreatedAt: time.Now().Add(-time.Hour),
		Listeners: []cluster.GatewayListener{
			{Name: "http", Port: 80, Protocol: "HTTP", AttachedRoutes: 1},
			{Name: "https", Port: 443, Protocol: "HTTPS", Hostname: "*.example.com", Certificates: []string{"infra/wildcard-tls"}, AttachedRoutes: 2},
			{Name: "https-b", Port: 443, Protocol: "HTTPS", Hostname: "*.example.com", Certificates: []string{"infra/wildcard-tls"}},
		}}
	got := GatewayItem(&src)
	if got.Name != "edge" || got.ClassName != "example-class" || got.AttachedRoutes != 3 || got.Tone != "ok" || len(got.Listeners) != 3 {
		t.Fatalf("%+v", got)
	}
	if len(got.Hostnames) != 1 || got.Hostnames[0] != "*.example.com" || len(got.Certificates) != 1 || got.Certificates[0] != "infra/wildcard-tls" {
		t.Errorf("允许的域名与证书（去重）：%v %v", got.Hostnames, got.Certificates)
	}
	no := false
	if g := GatewayItem(&cluster.Gateway{Ready: &no}); g.Tone != "warn" || g.Listeners == nil || g.Hostnames == nil || g.Certificates == nil {
		t.Errorf("不正常：%+v", g)
	}
	if g := GatewayItem(&cluster.Gateway{}); g.Tone != "" {
		t.Errorf("还没有状态：不上色 %+v", g)
	}
}
