package bedrock

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
)

// 自己填的接口地址用得上，前面的路径照留。不论客户端要连哪里，这里都只拨到假的服务端
func TestBaseURL_Used(t *testing.T) {
	fake := &fakeBedrock{}
	srv := httptest.NewTLSServer(fake.handler(t))
	defer srv.Close()
	onlyFake := srv.Client().Transport.(*http.Transport).Clone()
	onlyFake.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	for written, want := range map[string]string{"": "/model/m/converse-stream", "/": "/model/m/converse-stream", "/bedrock": "/bedrock/model/m/converse-stream"} {
		c, err := NewBedrockClient(llm.Config{APIKey: "test-key-placeholder", Model: "m", Region: "us-east-1", BaseURL: srv.URL + written}, func(o *bedrockruntime.Options) {
			o.HTTPClient = &http.Client{Transport: onlyFake}
			o.RetryMaxAttempts = 1
		})
		if err != nil {
			t.Fatal(err)
		}
		fake.gotPath = ""
		stream, err := c.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
		if err != nil {
			t.Errorf("填 …%s：%v", written, err)
			continue
		}
		for range stream {
		}
		if fake.gotPath != want {
			t.Errorf("填 …%s 时发到 %q，应为 %s", written, fake.gotPath, want)
		}
	}
}
