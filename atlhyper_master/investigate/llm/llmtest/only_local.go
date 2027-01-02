package llmtest

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// RunOnlyLocal 给用到真客户端的包的 TestMain 用：这个包的测试只许连本机，往外的请求都走一个连不上的代理
// （连本机的不走代理）。客户端没用上给的地址时会去连官方地址，所以不能只靠测试自己填对地址。
//
// 只挡得住照环境变量走代理的：用 http.DefaultTransport 的、各家 SDK 自己建的都是；
// 测试换上的客户端用 LocalClient，⛔ 不直接用 httptest 服务端给的那个（它不看代理）
func RunOnlyLocal(m *testing.M) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if err := os.Setenv(name, "http://127.0.0.1:1"); err != nil {
			panic(err)
		}
	}
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// OutsideAddress 本机以外的一个地址（保留给文档用的域名，后面没有服务）
const OutsideAddress = "https://llm.example.com"

// CheckOnlyLocal 让 client（建的时候填的是 OutsideAddress）问一次，核对请求停在连不上的代理那里，没有出网
func CheckOnlyLocal(t *testing.T, client llm.LLMClient) {
	t.Helper()
	t.Cleanup(func() { _ = client.Close() })
	stream, err := client.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		for _, c := range collectChunks(t, stream) {
			err = errors.Join(err, c.Error)
		}
	}
	if !stoppedAtProxy(err) {
		t.Errorf("往外的请求没有被挡住：%v", err)
	}
}

// stoppedAtProxy 请求是在连代理那一步失败的（net/http 给这一步的错误单独的名字）
func stoppedAtProxy(err error) bool {
	var failed *net.OpError
	return errors.As(err, &failed) && failed.Op == "proxyconnect"
}

// LocalClient 信任 server 证书的客户端，往外的请求同样受 RunOnlyLocal 管
func LocalClient(server *httptest.Server) *http.Client {
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment
	return &http.Client{Transport: transport}
}
