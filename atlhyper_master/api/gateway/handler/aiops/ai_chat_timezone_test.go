package aiops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	aiPkg "AtlHyper/atlhyper_master/investigate/ai"
)

// fakeChatAI 记下交给 AI 服务的提问；直接收尾
type fakeChatAI struct {
	aiPkg.AIService
	got *aiPkg.ChatRequest
}

func (f *fakeChatAI) Chat(_ context.Context, req *aiPkg.ChatRequest) (<-chan *aiPkg.ChatChunk, error) {
	f.got = req
	ch := make(chan *aiPkg.ChatChunk)
	close(ch)
	return ch, nil
}

// 提问带设备时区：只认 IANA 名（Local、偏移写法、乱写的一律 400）；不带时为 nil（回答写明 UTC）
func TestChat_TimeZone(t *testing.T) {
	for name, c := range map[string]struct {
		tz   string
		code int
		want string
	}{
		"东京":    {`,"timeZone":"Asia/Tokyo"`, http.StatusOK, "Asia/Tokyo"},
		"UTC":   {`,"timeZone":"UTC"`, http.StatusOK, "UTC"},
		"不带":    {``, http.StatusOK, ""},
		"Local": {`,"timeZone":"Local"`, http.StatusBadRequest, ""},
		"偏移写法":  {`,"timeZone":"+09:00"`, http.StatusBadRequest, ""},
		"乱写":    {`,"timeZone":"Mars/Olympus"`, http.StatusBadRequest, ""},
		"路径":    {`,"timeZone":"../etc/passwd"`, http.StatusBadRequest, ""},
	} {
		ai := &fakeChatAI{}
		body := `{"conversationId":7,"clusterId":"c1","message":"hi"` + c.tz + `}`
		req := httptest.NewRequest(http.MethodPost, "/api/v2/ai/chat", strings.NewReader(body))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
		rec := httptest.NewRecorder()
		NewAIHandler(ai, 0).Chat(rec, req)
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
			continue
		}
		if c.code != http.StatusOK {
			if ai.got != nil {
				t.Errorf("%s：不合格的时区不该交给 AI", name)
			}
			continue
		}
		got := ""
		if ai.got.TimeZone != nil {
			got = ai.got.TimeZone.String()
		}
		if got != c.want {
			t.Errorf("%s：交给 AI 的时区 %q", name, got)
		}
	}
}
