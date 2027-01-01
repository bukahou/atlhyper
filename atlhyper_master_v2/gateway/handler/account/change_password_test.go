package account

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// passwordChanger 只演改密码这一件
type passwordChanger struct {
	LocalAccounts
	changed *localaccounts.PasswordChanged
	err     error
}

func (p passwordChanger) ChangePassword(context.Context, int64, localaccounts.PasswordProof, string, localaccounts.Client) (*localaccounts.PasswordChanged, error) {
	return p.changed, p.err
}

func (passwordChanger) Rules() Rules { return Rules{LockThreshold: 10} }

// 改好了：回答与规格一致、没退干净的照实说，登录 Cookie 清掉、设备凭据换成新的；没改成的两个 Cookie 都不动
func TestChangePassword_CookiesAndAnswer(t *testing.T) {
	const path = "/api/v2/auth/account/password"
	for name, c := range map[string]struct {
		accounts passwordChanger
		status   int
		contains string
		cleared  bool
		device   string
	}{
		"改好了":   {passwordChanger{changed: &localaccounts.PasswordChanged{Device: "renewed-placeholder"}}, 200, `"sessionsKept":false,"programsKept":false`, true, "renewed-placeholder"},
		"登录没退成": {passwordChanger{changed: &localaccounts.PasswordChanged{SessionsKept: true}}, 200, `"sessionsKept":true,"programsKept":false`, true, ""},
		"程序没断成": {passwordChanger{changed: &localaccounts.PasswordChanged{ProgramsKept: true}}, 200, `"sessionsKept":false,"programsKept":true`, true, ""},
		"没改成":   {passwordChanger{err: localaccount.NewError(localaccount.CodeInvalidCredentials, "")}, 403, `"bad_credentials"`, false, ""},
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"currentPassword":"x","newPassword":"y"}`))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 7, Name: "alice", Level: 1, SessionID: "s-1", Kind: database.UserKindLocal}))
		rec := httptest.NewRecorder()
		NewAccountHandler(c.accounts, "").ChangePassword(rec, req)
		contract.AssertValid(t, http.MethodPost, path, c.status, rec.Body.Bytes())
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.contains) {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		cleared, device := false, ""
		for _, cookie := range rec.Result().Cookies() {
			switch cookie.Name {
			case handler.SessionCookieName:
				cleared = cookie.Value == "" && cookie.MaxAge < 0 && cookie.Path == handler.SessionCookiePath
			case DeviceCookieName:
				device = cookie.Value
			}
		}
		if cleared != c.cleared || device != c.device {
			t.Errorf("%s：清掉登录 Cookie = %v，设备凭据 = %q", name, cleared, device)
		}
	}
}
