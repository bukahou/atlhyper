package apm

import "testing"

// 阳性对照：同一个请求按新约定与旧约定各写一遍，两种都必须解析出来

// 现行约定（OpenTelemetry 1.20 以后，otelhttp 0.5x 起发的就是这一套）
var clientAttrsCurrent = map[string]string{
	"http.request.method":       "POST",
	"url.full":                  "http://media.shop.svc:9002/media.v1.AlbumService/GetByID",
	"server.address":            "media.shop.svc",
	"server.port":               "9002",
	"http.response.status_code": "404",
	"error.type":                "404",
}

var clientAttrsLegacy = map[string]string{
	"http.method":      "POST",
	"http.url":         "http://media.shop.svc:9002/media.v1.AlbumService/GetByID",
	"net.peer.name":    "media.shop.svc",
	"net.peer.port":    "9002",
	"http.status_code": "404",
}

var serverAttrsCurrent = map[string]string{
	"http.request.method":       "GET",
	"url.path":                  "/api/tracks/1892",
	"url.scheme":                "https",
	"server.address":            "api.example.com",
	"http.response.status_code": "500",
}

var serverAttrsLegacy = map[string]string{
	"http.method":      "GET",
	"http.target":      "/api/tracks/1892?page=2",
	"http.route":       "/api/tracks/{id}",
	"http.status_code": "500",
}

func TestHTTPOf_BothConventions(t *testing.T) {
	cases := []struct {
		name  string
		kind  string
		attrs map[string]string
		want  SpanHTTP
	}{
		{"调用别人 · 新名字", SpanKindClient, clientAttrsCurrent, SpanHTTP{Method: "POST", URL: "http://media.shop.svc:9002/media.v1.AlbumService/GetByID", Path: "/media.v1.AlbumService/GetByID", StatusCode: 404, Server: "media.shop.svc", ServerPort: 9002}},
		{"调用别人 · 旧名字", SpanKindClient, clientAttrsLegacy, SpanHTTP{Method: "POST", URL: "http://media.shop.svc:9002/media.v1.AlbumService/GetByID", Path: "/media.v1.AlbumService/GetByID", StatusCode: 404, Server: "media.shop.svc", ServerPort: 9002}},
		{"收请求 · 新名字", SpanKindServer, serverAttrsCurrent, SpanHTTP{Method: "GET", Path: "/api/tracks/1892", StatusCode: 500}},
		{"收请求 · 旧名字（路径去掉查询串）", SpanKindServer, serverAttrsLegacy, SpanHTTP{Method: "GET", Route: "/api/tracks/{id}", Path: "/api/tracks/1892", StatusCode: 500}},
	}
	for _, c := range cases {
		got := HTTPOf(c.kind, c.attrs)
		if got == nil {
			t.Errorf("%s：没有解析出 HTTP", c.name)
			continue
		}
		if *got != c.want {
			t.Errorf("%s：\n got %+v\nwant %+v", c.name, *got, c.want)
		}
	}
	if HTTPOf(SpanKindInternal, map[string]string{"gen_ai.operation.name": "chat"}) != nil {
		t.Error("不是 HTTP 的段应为 nil")
	}
}

func TestDBOf_BothConventions(t *testing.T) {
	want := SpanDB{System: "postgresql", Name: "shop", Operation: "SELECT", Table: "orders", Statement: "SELECT * FROM orders WHERE id = $1"}
	current := map[string]string{
		"db.system.name": "postgresql", "db.namespace": "shop", "db.operation.name": "SELECT",
		"db.collection.name": "orders", "db.query.text": "SELECT * FROM orders WHERE id = $1",
	}
	legacy := map[string]string{
		"db.system": "postgresql", "db.name": "shop", "db.operation": "SELECT",
		"db.sql.table": "orders", "db.statement": "SELECT * FROM orders WHERE id = $1",
	}
	for name, attrs := range map[string]map[string]string{"新名字": current, "旧名字": legacy} {
		got := DBOf(attrs)
		if got == nil || *got != want {
			t.Errorf("%s：got %+v，want %+v", name, got, want)
		}
	}
}

func TestRPCOf_BothConventions(t *testing.T) {
	got := RPCOf(map[string]string{"rpc.system": "grpc", "rpc.service": "shop.v1.Cart", "rpc.method": "Add"})
	if got == nil || *got != (SpanRPC{System: "grpc", Service: "shop.v1.Cart", Method: "Add"}) {
		t.Errorf("RPC：%+v", got)
	}
	if RPCOf(clientAttrsCurrent) != nil {
		t.Error("不是 RPC 的段应为 nil")
	}
}

func TestFoldPath(t *testing.T) {
	cases := map[string]string{
		"GET /api/tracks/1892":                   "GET /api/tracks/{id}",
		"GET /api/tracks/1":                      "GET /api/tracks/{id}",
		"GET /api/v2/browse/movie/30023/related": "GET /api/v2/browse/movie/{id}/related",
		"/a/1/2":                                 "/a/{id}/{id}",
		"/orders/0f8fad5b-d9cb-469f-a165-70867728950e/items": "/orders/{id}/items",
		"/api/v2/users/me":                    "/api/v2/users/me",
		"/files/123abc":                       "/files/123abc", // 不是纯数字
		"/v1/items/12.json":                   "/v1/items/12.json",
		"POST /media.v1.AlbumService/GetByID": "POST /media.v1.AlbumService/GetByID",
		"execute_tool query_cluster":          "execute_tool query_cluster",
		"/a/":                                 "/a/",
		"":                                    "",
		"2024":                                "2024", // 没有 / 的不当路径
	}
	for in, want := range cases {
		if got := FoldPath(in); got != want {
			t.Errorf("FoldPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOperationOf(t *testing.T) {
	cases := []struct {
		name, kind, spanName string
		attrs                map[string]string
		want                 string
	}{
		{"收请求 · 有路由模板", SpanKindServer, "GET /api/tracks/1892", map[string]string{"http.request.method": "GET", "http.route": "/api/tracks/{trackId}"}, "GET /api/tracks/{trackId}"},
		{"收请求 · 旧名字的方法 + 路由模板", SpanKindServer, "GET", map[string]string{"http.method": "GET", "http.route": "/api/tracks/{trackId}"}, "GET /api/tracks/{trackId}"},
		{"收请求 · 没有模板时折叠段名", SpanKindServer, "GET /api/tracks/1892", serverAttrsCurrent, "GET /api/tracks/{id}"},
		{"调用别人 · 新名字：方法 + 被调路径", SpanKindClient, "HTTP POST", clientAttrsCurrent, "POST /media.v1.AlbumService/GetByID"},
		{"调用别人 · 旧名字：方法 + 被调路径", SpanKindClient, "HTTP POST", clientAttrsLegacy, "POST /media.v1.AlbumService/GetByID"},
		{"调用别人 · 路径里有编号", SpanKindClient, "HTTP GET", map[string]string{"http.request.method": "GET", "url.full": "https://api.example.com/v1/users/42?x=1"}, "GET /v1/users/{id}"},
		{"调用别人 · 有地址模板", SpanKindClient, "HTTP GET", map[string]string{"http.request.method": "GET", "url.template": "/v1/users/{userId}", "url.full": "https://api.example.com/v1/users/42"}, "GET /v1/users/{userId}"},
		{"调用别人 · 远程调用", SpanKindClient, "shop.v1.Cart/Add", map[string]string{"rpc.system": "grpc", "rpc.service": "shop.v1.Cart", "rpc.method": "Add"}, "shop.v1.Cart/Add"},
		{"调用别人 · 没有属性时用段名", SpanKindClient, "HTTP POST", map[string]string{}, "HTTP POST"},
		{"内部段", SpanKindInternal, "execute_tool query_cluster", map[string]string{}, "execute_tool query_cluster"},
	}
	for _, c := range cases {
		if got := OperationOf(c.kind, c.spanName, c.attrs); got != c.want {
			t.Errorf("%s：%q，want %q", c.name, got, c.want)
		}
	}
}

func TestPeerOf(t *testing.T) {
	if got := PeerOf(SpanKindClient, clientAttrsCurrent); got != "media.shop.svc" {
		t.Errorf("新名字：%q", got)
	}
	if got := PeerOf(SpanKindClient, clientAttrsLegacy); got != "media.shop.svc" {
		t.Errorf("旧名字（net.peer.name）：%q", got)
	}
	if got := PeerOf(SpanKindClient, map[string]string{"peer.service": "billing", "server.address": "203.0.113.7"}); got != "billing" {
		t.Errorf("写明服务名时用它：%q", got)
	}
	if got := PeerOf(SpanKindClient, map[string]string{"db.system": "redis"}); got != "redis" {
		t.Errorf("只有数据库种类：%q", got)
	}
	if got := PeerOf(SpanKindServer, serverAttrsCurrent); got != "" {
		t.Errorf("收请求的段没有对端：%q", got)
	}
}

func TestSpanPeer(t *testing.T) {
	if p := SpanPeerOf(SpanKindClient, clientAttrsCurrent); p == nil || *p != (SpanPeer{Address: "media.shop.svc:9002"}) {
		t.Errorf("新名字：%+v", p)
	}
	if p := SpanPeerOf(SpanKindClient, clientAttrsLegacy); p == nil || *p != (SpanPeer{Address: "media.shop.svc:9002"}) {
		t.Errorf("旧名字：%+v", p)
	}
	if SpanPeerOf(SpanKindServer, serverAttrsCurrent) != nil {
		t.Error("收请求的段没有对端")
	}
	spans := []Span{
		{SpanId: "a", ServiceName: "gateway", SpanKind: SpanKindServer},
		{SpanId: "b", ParentSpanId: "a", ServiceName: "gateway", SpanKind: SpanKindClient, Peer: &SpanPeer{Address: "media.shop.svc:9002"}},
		{SpanId: "c", ParentSpanId: "b", ServiceName: "media", SpanKind: SpanKindServer},
		{SpanId: "d", ParentSpanId: "a", ServiceName: "gateway", SpanKind: SpanKindClient, Peer: &SpanPeer{Service: "billing"}}, // 被调方没埋点
	}
	AttachPeerServices(spans)
	if p := spans[1].Peer; p == nil || *p != (SpanPeer{Service: "media", Address: "media.shop.svc:9002"}) {
		t.Errorf("被调服务取下一段的服务：%+v", p)
	}
	if p := spans[3].Peer; p == nil || p.Service != "billing" {
		t.Errorf("下一段不在链路里时保留埋点写明的：%+v", p)
	}
	if spans[0].Peer != nil || spans[2].Peer != nil {
		t.Error("收请求的段不填对端")
	}
}

// 被调的服务与自己同名、在另一个命名空间或外面的机器上：是另一个服务；自己调自己的不填
func TestAttachPeerServices_SameNameElsewhere(t *testing.T) {
	inShop := SpanResource{NamespaceName: "shop"}
	for name, c := range map[string]struct {
		callee SpanResource
		want   bool
	}{
		"另一个命名空间": {SpanResource{NamespaceName: "bank"}, true},
		"外面的机器上":  {SpanResource{MachineName: "docker-01"}, true},
		"自己":      {inShop, false},
	} {
		spans := []Span{
			{SpanId: "a", ServiceName: "checkout", SpanKind: SpanKindClient, Resource: inShop},
			{SpanId: "b", ParentSpanId: "a", ServiceName: "checkout", SpanKind: SpanKindServer, Resource: c.callee},
		}
		AttachPeerServices(spans)
		if got := spans[0].Peer != nil && spans[0].Peer.Service == "checkout"; got != c.want {
			t.Errorf("%s：填了被调服务 = %v，要 %v", name, got, c.want)
		}
	}
}
