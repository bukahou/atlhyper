package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

const testProgramID = "https://client.example.com/oauth/app"

type fakePrograms struct {
	Programs
	err           error // Continue、Allow、Deny 的回答
	prompt        *programaccess.Prompt
	disconnectErr error
	done          []string
}

func (f *fakePrograms) Enabled() bool    { return true }
func (f *fakePrograms) Endpoint() string { return "https://atlhyper.example.com/mcp" }

func (f *fakePrograms) Connections(context.Context, int64) ([]programaccess.Connection, error) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	program := programaccess.Program{ID: testProgramID, Host: "client.example.com"}
	return []programaccess.Connection{{Program: program, ConnectedAt: at}, {Program: program, ConnectedAt: at, LastUsedAt: at.Add(time.Hour)}}, f.err
}

func (f *fakePrograms) Continue(context.Context, string, int64) (*programaccess.Step, error) {
	if f.prompt != nil {
		return &programaccess.Step{Prompt: f.prompt}, nil
	}
	return &programaccess.Step{RedirectURL: "https://client.example.com/callback?code=x"}, f.err
}

func (f *fakePrograms) Allow(context.Context, string, int64) (*programaccess.Decision, error) {
	f.done = append(f.done, "允许")
	return &programaccess.Decision{RedirectURL: "https://client.example.com/callback?code=x", ProgramID: testProgramID}, f.err
}

func (f *fakePrograms) Deny(context.Context, string, int64) (*programaccess.Decision, error) {
	return &programaccess.Decision{RedirectURL: "https://client.example.com/callback?error=access_denied", ProgramID: testProgramID}, f.err
}

func (f *fakePrograms) Disconnect(_ context.Context, userID int64, programID string) error {
	f.done = append(f.done, fmt.Sprintf("断开 %d 的 %s", userID, programID))
	return f.disconnectErr
}

func (f *fakePrograms) DisconnectAll(_ context.Context, userID int64) error {
	f.done = append(f.done, fmt.Sprintf("断开 %d 的全部", userID))
	return f.disconnectErr
}

// logins 依次的几次核对各得到什么
type logins struct {
	results []error
	asked   int
}

func (l *logins) VerifyAccessToken(context.Context, string) (*session.Login, error) {
	err := l.results[min(l.asked, len(l.results)-1)]
	l.asked++
	if err != nil {
		return nil, err
	}
	return &session.Login{SessionID: "s-1", User: &database.User{ID: 7, Username: "alice", Kind: database.UserKindLocal, Role: 1, Status: 1}}, nil
}

// press 发一次，回答要与规格里 path 的写法一致。中间件已经认出是 alice（那是读正文之前）
func press(t *testing.T, h http.HandlerFunc, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token")
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 7, Name: "alice", Level: 1, SessionID: "s-1"}))
	rec := httptest.NewRecorder()
	h(rec, req)
	contract.AssertValid(t, http.MethodPost, path, rec.Code, rec.Body.Bytes())
	var answer struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)
	return rec.Code, answer.Code
}

const (
	pathContinue      = "/api/v2/auth/connect/request"
	pathAllow         = "/api/v2/auth/connect/allow"
	pathDeny          = "/api/v2/auth/connect/deny"
	pathDisconnect    = "/api/v2/auth/account/programs/disconnect"
	pathDisconnectAll = "/api/v2/auth/account/programs/disconnect-all"
)

// 记下允许之后再看一次登录：这中间被作废了（在别处改了密码、停用了），断开已经做过一遍，刚记下的这个要当场收回
func TestAllow_TakenBackWhenTheSessionEndedMeanwhile(t *testing.T) {
	const body = `{"ticket":"t","accountId":7}`
	for _, c := range []struct {
		name          string
		sessions      []error
		disconnectErr error
		status        int
		code          string
		done          string
	}{
		{"登录还在", []error{nil, nil}, nil, 200, "", "允许"},
		{"正文读完时就不在了", []error{session.ErrSessionEnded}, nil, 401, "session_expired", ""},
		{"记下之后不在了", []error{nil, session.ErrSessionEnded}, nil, 401, "session_expired", "允许 断开 7 的 " + testProgramID},
		{"记下之后核对不了：当成不在", []error{nil, session.ErrUnavailable}, nil, 503, "internal", "允许 断开 7 的 " + testProgramID},
		{"收不回来：照实说", []error{nil, session.ErrSessionEnded}, errors.New("db locked"), 503, "programs_kept", "允许 断开 7 的 " + testProgramID},
	} {
		programs := &fakePrograms{disconnectErr: c.disconnectErr}
		status, code := press(t, NewProgramsHandler(programs, &logins{results: c.sessions}, nil).Allow, pathAllow, body)
		if status != c.status || code != c.code || strings.Join(programs.done, " ") != c.done {
			t.Errorf("%s：%d %s，做了 %q；应为 %d %s、%q", c.name, status, code, programs.done, c.status, c.code, c.done)
		}
	}
}

// 没断干净照实说、可以再来；⛔ 不装成功
func TestDisconnect_SaysWhenItMayBeIncomplete(t *testing.T) {
	programs := &fakePrograms{disconnectErr: errors.New("db locked")}
	h := NewProgramsHandler(programs, &logins{results: []error{nil}}, nil)
	for name, attempt := range map[string]func() (int, string){
		"断开一个": func() (int, string) {
			return press(t, h.Disconnect, pathDisconnect, `{"programId":"`+testProgramID+`"}`)
		},
		"断开全部": func() (int, string) { return press(t, h.DisconnectAll, pathDisconnectAll, `{}`) },
	} {
		programs.disconnectErr = errors.New("db locked")
		if status, code := attempt(); status != 503 || code != "programs_kept" {
			t.Errorf("%s：%d %s", name, status, code)
		}
		programs.disconnectErr = nil
		if status, _ := attempt(); status != 200 {
			t.Errorf("%s再来一次：%d", name, status)
		}
	}
}

// 连接走不下去的每一种，三个入口给的原因代码一样
func TestConnectFailures(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{programaccess.ErrNotEnabled, 404, "not_found"},
		{programaccess.ErrRequestExpired, 410, "connect_expired"},
		{programaccess.ErrPromptChanged, 409, "connect_prompt_changed"},
		{fmt.Errorf("%w: detail", programaccess.ErrRequestInvalid), 400, "connect_invalid"},
		{programaccess.ErrProgramUnavailable, 503, "connect_program_unavailable"},
		{errors.New("disk I/O error"), 503, "internal"},
	} {
		h := NewProgramsHandler(&fakePrograms{err: c.err}, &logins{results: []error{nil}}, nil)
		for name, attempt := range map[string]func() (int, string){
			"打开": func() (int, string) { return press(t, h.Continue, pathContinue, `{"request":"x"}`) },
			"允许": func() (int, string) { return press(t, h.Allow, pathAllow, `{"ticket":"t","accountId":7}`) },
			"拒绝": func() (int, string) { return press(t, h.Deny, pathDeny, `{"ticket":"t","accountId":7}`) },
		} {
			if name == "打开" && c.err == programaccess.ErrPromptChanged {
				continue // 打开就是重新看一遍，不会有这一种
			}
			if status, code := attempt(); status != c.status || code != c.code {
				t.Errorf("%v · %s：%d %s，应为 %d %s", c.err, name, status, code, c.status, c.code)
			}
		}
	}
	h := NewProgramsHandler(&fakePrograms{}, &logins{results: []error{nil}}, nil)
	if status, code := press(t, h.Allow, pathAllow, `{"ticket":"t","accountId":8}`); status != 409 || code != "connect_account_changed" {
		t.Errorf("页面上写的是别的账号：%d %s", status, code)
	}
}

// 允许页要的与「已连接的程序」：样子与规格一致；用过的时刻不知道时是 null；带着一次性凭证的回答不许缓存
func TestProgramViews(t *testing.T) {
	programs := &fakePrograms{prompt: &programaccess.Prompt{Ticket: "t", Program: programaccess.Program{ID: testProgramID, Host: "client.example.com", ClaimedName: "Example"}, ReturnsTo: "localhost:53682", ReturnsToThisComputer: true}}
	h := NewProgramsHandler(programs, &logins{results: []error{nil}}, func(level int) []model.MCPDataKind {
		if level != 1 {
			t.Errorf("按 %d 级算的", level)
		}
		return []model.MCPDataKind{model.MCPSeesIncidents, model.MCPSeesLogs}
	})
	for path, handle := range map[string]http.HandlerFunc{pathContinue: h.Continue, pathDeny: h.Deny} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"request":"x","ticket":"t","accountId":7}`))
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		handle(rec, req)
		contract.AssertResponse(t, http.MethodPost, path, http.StatusOK, rec.Body.Bytes(), "data.redirectUrl", "data.prompt", "data.prompt.*")
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s 可以缓存：%v", path, rec.Header())
		}
	}
	// 阳性对照：允许页的那一份每个字段都有
	req := httptest.NewRequest(http.MethodPost, pathContinue, strings.NewReader(`{"request":"x"}`))
	req.Header.Set("Authorization", "Bearer token")
	asked := httptest.NewRecorder()
	h.Continue(asked, req)
	contract.AssertResponse(t, http.MethodPost, pathContinue, http.StatusOK, asked.Body.Bytes(), "data.redirectUrl")

	rec := httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/account/programs", nil))
	contract.AssertResponse(t, http.MethodGet, "/api/v2/auth/account/programs", http.StatusOK, rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"lastUsedAt":null`) || !strings.Contains(rec.Body.String(), `"lastUsedAt":"2026-12-01T01:00:00Z"`) {
		t.Errorf("%s", rec.Body)
	}
}

var _ middleware.AccessVerifier = (*logins)(nil)
