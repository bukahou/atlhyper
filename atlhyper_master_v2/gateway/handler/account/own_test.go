package account

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// mailAccounts 凭验证码的几件，结果都是 err；记下收到的
type mailAccounts struct {
	LocalAccounts
	err   error
	calls []string
}

func (m *mailAccounts) note(call string) error {
	m.calls = append(m.calls, call)
	return m.err
}
func (m *mailAccounts) MailPasswordCode(_ context.Context, email string, l wording.Language, _ localaccounts.Client) error {
	return m.note("start " + email + " " + string(l))
}
func (m *mailAccounts) SetPasswordByCode(_ context.Context, email, code, password string, _ localaccounts.Client) (*localaccounts.PasswordSet, error) {
	tokens := &session.Tokens{AccessToken: "placeholder-access-token", AccessTTL: time.Minute, RefreshToken: "placeholder-refresh-token", RefreshExpiresAt: time.Now().Add(time.Hour), User: &database.User{ID: 7, Kind: database.UserKindLocal}}
	return &localaccounts.PasswordSet{SignedIn: &localaccounts.SignedIn{Tokens: tokens}}, m.note("finish " + email + " " + code + " " + password)
}
func (m *mailAccounts) FindListed(context.Context, string) (*database.User, error) { return nil, nil }
func (m *mailAccounts) MailOwnPasswordCode(_ context.Context, id int64, l wording.Language, _ localaccounts.Client) error {
	return m.note("own " + string(l))
}
func (m *mailAccounts) Rename(_ context.Context, _ int64, name string) error {
	return m.note("rename " + name)
}
func (m *mailAccounts) MailOwnEmailCode(_ context.Context, login localaccounts.Login, email string, l wording.Language, _ localaccounts.Client) error {
	return m.note("add " + email + " " + string(l) + " " + login.AuthenticatedAt.Format(time.DateOnly))
}
func (m *mailAccounts) AddOwnEmail(_ context.Context, login localaccounts.Login, email, code string) (string, error) {
	return "", m.note("added " + email + " " + code + " " + login.SessionID)
}
func (*mailAccounts) CanMailCode(context.Context) (bool, error) { return true, nil }
func (*mailAccounts) Rules() Rules {
	return Rules{MinPasswordLength: 12, MaxPasswordLength: 128, SetupCodeTTL: 24 * time.Hour, LockThreshold: 10, MaxLockout: time.Hour, CodeDigits: 6, CodeTTL: 10 * time.Minute, CodeResend: time.Minute}
}

// 每个接口、每种结果的状态码与响应都和规格一致；做得成的响应里规格写的每一项都在
func TestMailCodeEndpoints_MatchSpec(t *testing.T) {
	input := model.NewInputProblem(localaccounts.ErrBadAccountInput, "email", "format", nil, "邮箱格式不对")
	tooOften := &localaccount.Error{Code: localaccount.CodeThrottled, Dimension: localaccount.DimensionAddress, RetryAfter: time.Minute}
	fromHere := &localaccount.Error{Code: localaccount.CodeThrottled, Dimension: localaccount.DimensionSource, RetryAfter: time.Minute}
	badPassword := &localaccount.Error{Code: localaccount.CodePasswordRejected, Problems: []localaccount.PasswordProblem{{Field: "password", Problem: "too_short", Params: map[string]int{"min": 12}}}}
	down := localaccount.NewError(localaccount.CodeLookupUnavailable, "")
	stale := &model.ReauthRequired{Method: model.ReauthPassword}
	type outcome struct {
		err    error
		status int
		code   string
	}
	for _, c := range []struct {
		path, body, call string
		handle           func(h *Handler) http.HandlerFunc
		status           int
		outcomes         []outcome
	}{
		{"/api/v2/auth/password/start", `{"email":"alice@example.com","language":"ja"}`, "start alice@example.com ja", func(h *Handler) http.HandlerFunc { return h.StartPassword }, 202,
			[]outcome{{input, 400, "invalid_params"}, {model.ErrMailNotConfigured, 409, "mail_not_configured"}, {down, 503, "internal"}}},
		{"/api/v2/auth/password/finish", `{"email":"alice@example.com","code":"123456","newPassword":"x"}`, "finish alice@example.com 123456 x", func(h *Handler) http.HandlerFunc { return h.FinishPassword }, 200,
			[]outcome{{model.ErrMailCodeInvalid, 400, "mail_code_invalid"}, {badPassword, 400, "invalid_params"}, {fromHere, 429, "source_locked"}, {down, 503, "internal"}}},
		{"/api/v2/auth/account/password/code", `{"language":"zh"}`, "own zh", func(h *Handler) http.HandlerFunc { return h.SendOwnPasswordCode }, 202,
			[]outcome{{model.ErrPasswordProofChanged, 409, "password_proof_changed"}, {tooOften, 429, "rate_limited"}, {down, 503, "internal"}}},
		{"/api/v2/auth/account/name", `{"name":"Alice"}`, "rename Alice", func(h *Handler) http.HandlerFunc { return h.Rename }, 200, []outcome{{input, 400, "invalid_params"}}},
		{"/api/v2/auth/account/email/start", `{"email":"ops@example.com","language":"en"}`, "add ops@example.com en 2026-12-29", func(h *Handler) http.HandlerFunc { return h.StartOwnEmail }, 202,
			[]outcome{{input, 400, "invalid_params"}, {stale, 403, "reauth_required"}, {database.ErrEmailTaken, 409, "email_taken"}, {model.ErrEmailAlreadySet, 409, "email_already_set"},
				{model.ErrMailNotConfigured, 409, "mail_not_configured"}, {tooOften, 429, "rate_limited"}, {down, 503, "internal"}}},
		{"/api/v2/auth/account/email/finish", `{"email":"ops@example.com","code":"123456"}`, "added ops@example.com 123456 s-1", func(h *Handler) http.HandlerFunc { return h.FinishOwnEmail }, 200,
			[]outcome{{model.ErrMailCodeInvalid, 400, "mail_code_invalid"}, {localaccount.NewError(localaccount.CodeEmailTaken, ""), 409, "email_taken"}, {down, 503, "internal"}}},
	} {
		call := func(err error, body string, p middleware.Principal) (*httptest.ResponseRecorder, *mailAccounts) {
			accounts, rec := &mailAccounts{err: err}, httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(body))
			c.handle(NewAccountHandler(accounts, ""))(rec, req.WithContext(middleware.WithPrincipal(req.Context(), p)))
			return rec, accounts
		}
		me := middleware.Principal{UserID: 7, Name: "ops", SessionID: "s-1", Kind: database.UserKindLocal, AuthenticatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}
		rec, accounts := call(nil, c.body, me)
		if rec.Code != c.status || len(accounts.calls) != 1 || accounts.calls[0] != c.call {
			t.Errorf("%s：%d %s，收到 %v", c.path, rec.Code, rec.Body, accounts.calls)
		}
		contract.AssertResponse(t, http.MethodPost, c.path, c.status, rec.Body.Bytes(), "data.user.upstream")
		for _, o := range c.outcomes {
			rec, _ := call(o.err, c.body, me)
			contract.AssertValid(t, http.MethodPost, c.path, o.status, rec.Body.Bytes())
			if rec.Code != o.status || !strings.Contains(rec.Body.String(), `"code":"`+o.code+`"`) {
				t.Errorf("%s：%d %s，应为 %d %s", c.path, rec.Code, rec.Body, o.status, o.code)
			}
		}
		if strings.Contains(c.body, "language") {
			rec, accounts := call(nil, strings.NewReplacer("ja", "xx", "zh", "xx", "en", "xx").Replace(c.body), me)
			contract.AssertValid(t, http.MethodPost, c.path, 400, rec.Body.Bytes())
			if len(accounts.calls) != 0 {
				t.Errorf("%s：没有这种语言也去做了", c.path)
			}
		}
		if strings.Contains(c.path, "/account/") { // 用外部账号登录的：密码、名字、邮箱都不归这里
			rec, accounts := call(errors.New("不该走到"), c.body, middleware.Principal{UserID: 8, Kind: database.UserKindSocial})
			contract.AssertValid(t, http.MethodPost, c.path, 409, rec.Body.Bytes())
			if rec.Code != 409 || len(accounts.calls) != 0 || !strings.Contains(rec.Body.String(), `"reason":"social"`) {
				t.Errorf("%s：%d %s", c.path, rec.Code, rec.Body)
			}
		}
	}

	rec := httptest.NewRecorder()
	NewAccountHandler(&mailAccounts{}, "").GetRules(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/account-rules", nil))
	contract.AssertResponse(t, http.MethodGet, "/api/v2/auth/account-rules", 200, rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"canMailCode":true,"codeDigits":6,"codeMinutes":10,"codeResendSeconds":60`) {
		t.Errorf("%s", rec.Body)
	}
}
