package probe

import (
	"encoding/json"
	"testing"
)

// 主控与 Agent 版本错开：改版前的 Agent 不带回应头三项 ⇒ 新主控读出来 HeadersKnown = false（不知道，不是「回应里没有」）；
// 改版后的 Agent 带上 ⇒ 改版前的主控（结构里没有这三项，按 json.Unmarshal 读）照常读出原来的四项
func TestAttemptJSON_MixedVersions(t *testing.T) {
	var fromOldAgent []HostLatest
	if err := json.Unmarshal([]byte(`[{"host":"shop.example.com","attempts":[{"at":"2026-12-01T00:00:00Z","path":"/","statusCode":404,"errorType":""}]}]`), &fromOldAgent); err != nil {
		t.Fatal(err)
	}
	if a := fromOldAgent[0].Attempts[0]; a.StatusCode != 404 || a.HeadersKnown || a.Server != "" || a.ContentType != "" {
		t.Errorf("旧 Agent 的结果：%+v", a)
	}

	newAgent, err := json.Marshal([]HostLatest{{Host: "shop.example.com", Attempts: []Attempt{{At: "2026-12-01T00:00:00Z", Path: "/", StatusCode: 404,
		HeadersKnown: true, Server: "gw-a", ContentType: "text/plain"}}}})
	if err != nil {
		t.Fatal(err)
	}
	type oldAttempt struct {
		At         string `json:"at"`
		Path       string `json:"path"`
		StatusCode int    `json:"statusCode"`
		ErrorType  string `json:"errorType"`
	}
	type oldHostLatest struct {
		Host     string       `json:"host"`
		Attempts []oldAttempt `json:"attempts"`
	}
	var atOldMaster []oldHostLatest
	if err := json.Unmarshal(newAgent, &atOldMaster); err != nil {
		t.Fatalf("旧主控读新 Agent 的结果：%v", err)
	}
	if a := atOldMaster[0].Attempts[0]; a.StatusCode != 404 || a.At != "2026-12-01T00:00:00Z" {
		t.Errorf("旧主控读出的四项：%+v", a)
	}

	// 记下了但回应里没有 Server 头：空串不写出来，HeadersKnown 照样带着
	b, _ := json.Marshal(Attempt{StatusCode: 200, HeadersKnown: true, ContentType: "application/json"})
	var back Attempt
	if err := json.Unmarshal(b, &back); err != nil || !back.HeadersKnown || back.Server != "" || back.ContentType != "application/json" {
		t.Errorf("往返：%s → %+v %v", b, back, err)
	}
}
