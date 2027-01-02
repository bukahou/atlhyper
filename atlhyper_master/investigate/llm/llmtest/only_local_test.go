package llmtest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMain(m *testing.M) { RunOnlyLocal(m) }

// 往外的请求停在连不上的代理那里，连本机的照常；测试换上的客户端也一样
func TestRunOnlyLocal(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	for name, c := range map[string]struct {
		client *http.Client
		local  string
	}{"默认的": {http.DefaultClient, plain.URL}, "信任假服务端证书的": {LocalClient(server), server.URL}} {
		for _, outside := range []string{OutsideAddress, "http://llm.example.com"} {
			resp, err := c.client.Get(outside)
			if err == nil {
				_ = resp.Body.Close()
			}
			if !stoppedAtProxy(err) {
				t.Errorf("%s客户端连 %s 没有被挡住：%v", name, outside, err)
			}
		}
		resp, err := c.client.Get(c.local)
		if err != nil {
			t.Errorf("%s客户端连不上本机：%v", name, err)
			continue
		}
		_ = resp.Body.Close()
	}
}
