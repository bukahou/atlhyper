package errorgroups

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func frameNames(s *model.ErrorStack) []string {
	out := []string{}
	for _, f := range s.Frames {
		out = append(out, f.Function)
	}
	return out
}

func TestParseStack_Go(t *testing.T) {
	text := "goroutine 42 [running]:\n" +
		"runtime/debug.Stack()\n\t/usr/local/go/src/runtime/debug/stack.go:26 +0x5e\n" +
		"example.com/shop/inventory.(*Client).ReserveStock(0xc000123, {0x1, 0x2})\n\t/app/inventory/client.go:88 +0x1d\n" +
		"example.com/shop/order.(*Service).CreateOrder(...)\n\t/app/order/service.go:142\n" +
		"net/http.HandlerFunc.ServeHTTP(0x0?, {0x0?, 0x0?})\n\t/usr/local/go/src/net/http/server.go:2220 +0x29\n" +
		"created by net/http.(*Server).Serve in goroutine 1\n\t/usr/local/go/src/net/http/server.go:3360 +0x485\n"
	s := parseStack(text)
	if s == nil || len(s.Frames) != 5 {
		t.Fatalf("5 帧：%+v", s)
	}
	f := s.Frames[1]
	if f.Function != "example.com/shop/inventory.(*Client).ReserveStock" || f.File != "/app/inventory/client.go" || f.Line != 88 || f.Class != "own" {
		t.Errorf("自己的代码那一帧：%+v", f)
	}
	if s.Frames[2].Line != 142 || s.Frames[0].Class != "lib" || s.Frames[4].Function != "net/http.(*Server).Serve" {
		t.Errorf("其余帧：%v", frameNames(s))
	}
	if s.LibFrames != 3 {
		t.Errorf("库的帧 3 个：%d", s.LibFrames)
	}
}

func TestParseStack_JVM(t *testing.T) {
	text := "java.net.SocketTimeoutException: Read timed out\n" +
		"\tat java.base/java.net.SocketInputStream.socketRead0(Native Method)\n" +
		"\tat com.example.shop.InventoryClient.reserve(InventoryClient.java:88)\n" +
		"\tat com.example.shop.CheckoutController.post(CheckoutController.java:57)\n" +
		"\t... 12 more\n"
	s := parseStack(text)
	if s == nil || len(s.Frames) != 3 {
		t.Fatalf("3 帧：%+v", s)
	}
	if s.Frames[0].Function != "java.net.SocketInputStream.socketRead0" || s.Frames[0].Class != "lib" || s.Frames[0].File != "Native Method" {
		t.Errorf("运行时那一帧：%+v", s.Frames[0])
	}
	if f := s.Frames[1]; f.File != "InventoryClient.java" || f.Line != 88 || f.Class != "own" {
		t.Errorf("自己的代码：%+v", f)
	}
}

func TestParseStack_Python(t *testing.T) {
	text := "Traceback (most recent call last):\n" +
		"  File \"/app/handlers.py\", line 12, in checkout\n    reserve()\n" +
		"  File \"/usr/lib/python3/site-packages/requests/api.py\", line 59, in request\n    return session.request()\n" +
		"requests.exceptions.Timeout: timed out\n"
	s := parseStack(text)
	if s == nil || len(s.Frames) != 2 || s.Frames[0].Function != "request" || s.Frames[0].Class != "lib" || s.Frames[1].Function != "checkout" || s.Frames[1].Line != 12 {
		t.Fatalf("最里层在前：%+v", s)
	}
}

func TestParseStack_Node(t *testing.T) {
	text := "Error: connect ECONNREFUSED\n" +
		"    at TCPConnectWrap.afterConnect [as oncomplete] (node:net:1555:16)\n" +
		"    at reserve (/app/src/inventory.js:88:11)\n" +
		"    at /app/node_modules/express/lib/router/layer.js:95:5\n"
	s := parseStack(text)
	if s == nil || len(s.Frames) != 3 {
		t.Fatalf("3 帧：%+v", s)
	}
	if f := s.Frames[1]; f.Function != "reserve" || f.File != "/app/src/inventory.js" || f.Line != 88 || f.Class != "own" {
		t.Errorf("自己的代码：%+v", f)
	}
	if f := s.Frames[2]; f.Function != "(anonymous)" || f.Class != "lib" || f.Line != 95 {
		t.Errorf("没有函数名的一帧：%+v", f)
	}
}

func TestParseStack_Unknown(t *testing.T) {
	if s := parseStack("something went wrong"); s != nil {
		t.Errorf("认不出时为 nil：%+v", s)
	}
	if s := parseStack(""); s != nil {
		t.Errorf("空堆栈为 nil：%+v", s)
	}
}

func TestFingerprint(t *testing.T) {
	a := Fingerprint(apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "TimeoutError", Operation: "POST /checkout"})
	if len(a) != 16 || !model.ValidErrorFingerprint(a) {
		t.Fatalf("16 位十六进制：%q", a)
	}
	if a != Fingerprint(apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "TimeoutError", Operation: "POST /checkout"}) {
		t.Error("同一种错误指纹相同")
	}
	// 分隔符撞车：服务名里带竖线也不会和另一种撞成一个
	if Fingerprint(apm.ErrorGroupKey{Service: "a|b", Namespace: "shop", ErrorType: "c"}) == Fingerprint(apm.ErrorGroupKey{Service: "a", Namespace: "shop", ErrorType: "b|c"}) {
		t.Error("不同的三项不能撞成同一个指纹")
	}
	if Fingerprint(apm.ErrorGroupKey{Service: "s", Namespace: "shop", Operation: "op"}) == Fingerprint(apm.ErrorGroupKey{Service: "s", Namespace: "shop", ErrorType: "E", Operation: "op"}) {
		t.Error("类型为空的是另一种")
	}
	for _, bad := range []string{"", "ABCDEF0123456789", "0123456789abcde", "../../etc/passwd0"} {
		if model.ValidErrorFingerprint(bad) {
			t.Errorf("%q 不是合格的指纹", bad)
		}
	}
}
