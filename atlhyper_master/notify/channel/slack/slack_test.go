package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/channel"
)

// 占位：不是任何真实系统的地址
const secretPath = "/services/T000/B000/placeholder-not-a-real-token"

func TestSlackNotifier_SendsPayload(t *testing.T) {
	var gotBody slackPayload
	var gotContentType, rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		rawBody = string(raw)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := NewNotifier(server.URL + secretPath)
	err := notifier.Send(context.Background(), &channel.Message{Subject: "[prod] 高 · shop/deployment/api", Body: "*正文*"})
	if err != nil {
		t.Fatalf("发送应成功: %v", err)
	}
	if gotContentType != "application/json" || gotBody.Text != "[prod] 高 · shop/deployment/api" ||
		len(gotBody.Blocks) != 1 || gotBody.Blocks[0].Text.Text != "*正文*" {
		t.Errorf("请求体不对: contentType=%q body=%+v", gotContentType, gotBody)
	}
	// 文字里原样写着的网址与 @ 不自动变成链接和提醒，也不展开预览（没写时 Slack 默认都做）
	for _, want := range []string{`"verbatim":true`, `"unfurl_links":false`, `"unfurl_media":false`} {
		if !strings.Contains(rawBody, want) {
			t.Errorf("请求体里没有 %s：%s", want, rawBody)
		}
	}
}

// Go 的 http.Client 报错会带完整 URL（Post "https://…/services/XXX": …）。
// Webhook 地址本身就是凭据：错误信息里不能有它的任何一段 —— 路径、主机、端口都不行
func TestSlackNotifier_ErrorsNeverContainWebhookURL(t *testing.T) {
	// 起一个服务再关掉：地址合法，但连接一定被拒绝
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 对端把请求地址原样写回响应体：也不能因此泄漏
		http.Error(w, "bad request to "+r.Host+r.URL.Path, http.StatusInternalServerError)
	}))
	defer failing.Close()

	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/elsewhere", http.StatusFound)
	}))
	defer redirecting.Close()

	cases := []struct {
		name    string
		baseURL string
	}{
		{"连接被拒绝", closedURL},
		{"对端返回 500 并回显地址", failing.URL},
		{"对端重定向（不跟随）", redirecting.URL},
		{"主机名解析不了", "http://webhook-host.invalid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			webhookURL := c.baseURL + secretPath
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			err := NewNotifier(webhookURL).Send(ctx, &channel.Message{Subject: "s", Body: "b"})
			if err == nil {
				t.Fatal("应当失败")
			}
			message := err.Error()
			host := strings.TrimPrefix(c.baseURL, "http://")
			for _, leaked := range []string{webhookURL, secretPath, "placeholder-not-a-real-token", host, "webhook-host.invalid"} {
				if strings.Contains(message, leaked) {
					t.Errorf("错误信息泄漏了 %q：%s", leaked, message)
				}
			}
			if strings.TrimSpace(message) == "" {
				t.Error("错误信息不应为空：管理员需要知道失败的大致原因")
			}
		})
	}
}

func TestSlackNotifier_NonOKStatusIsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid_payload", http.StatusBadRequest)
	}))
	defer server.Close()

	err := NewNotifier(server.URL+secretPath).Send(context.Background(), &channel.Message{Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "invalid_payload") {
		t.Errorf("应报出状态码与对端给的原因，实际 %v", err)
	}
}

// Slack 返回非 200 算对端拒绝；连不上的地址算连不上
func TestSlackSend_ErrorKinds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("invalid_token"))
	}))
	defer srv.Close()
	err := NewNotifier(srv.URL+"/services/T/B/X").Send(context.Background(), &channel.Message{Subject: "s", Body: "b"})
	if channel.ErrorKindOf(err) != channel.SendErrorRejected {
		t.Errorf("403 应为 rejected：%v", err)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	addr := closed.URL
	closed.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = NewNotifier(addr+"/services/T/B/X").Send(ctx, &channel.Message{Subject: "s", Body: "b"})
	if k := channel.ErrorKindOf(err); k != channel.SendErrorUnreachable && k != channel.SendErrorTimeout {
		t.Errorf("连不上的地址应为 unreachable：%q %v", k, err)
	}
}
