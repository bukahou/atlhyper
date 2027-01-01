package programaccess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/reconfirm"
	"AtlHyper/common/logger/loggertest"
)

// signedInAt 他最近一次在那边确认是什么时候、经哪一家（登录时记的）
func (r *rig) signedInAt(at time.Time, upstream string) {
	r.t.Helper()
	if _, err := r.db.Conn.Exec(`UPDATE users SET last_login_at = ?, upstream = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), upstream, r.alice); err != nil {
		r.t.Fatal(err)
	}
}

// renew 拿续期令牌去续，返回状态码、应答与新的续期令牌
func (r *rig) renew(refresh string) (int, string, string) {
	r.t.Helper()
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {program}, "refresh_token": {refresh}, "resource": {siteURL + "/mcp"}}
	req := httptest.NewRequest(http.MethodPost, siteURL+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := r.serve(req)
	return rec.Code, rec.Body.String(), field(rec.Body.String(), "refresh_token")
}

// 外部程序的续期看他最近一次在那边确认是什么时候：到了天数就被拒，手里那张访问令牌用到它自己到期（最长一小时）；
// 本人在网页上重新登录之后，同一张续期令牌接着能续。不要确认的、没到天数的不受影响
func TestRenewal_WaitsForTheMemberToConfirmAgain(t *testing.T) {
	const day = 24 * time.Hour
	_, logs := loggertest.CaptureExport(t)
	r := newRig(t)
	for label, c := range map[string]struct {
		every    map[string]time.Duration
		at       time.Duration
		upstream string
		refused  bool
	}{
		"没到天数":     {map[string]time.Duration{"google": 7 * day}, 7*day - time.Minute, "google", false},
		"到了天数":     {map[string]time.Duration{"google": 7 * day}, 7*day + time.Minute, "google", true},
		"这一家不要确认":  {map[string]time.Duration{"google": 0, "corp": day}, 60 * day, "google", false},
		"这一家已经去掉了": {map[string]time.Duration{"corp": 0}, time.Minute, "google", true},
		"以前的版本记的主机名，不要确认": {map[string]time.Duration{"google": 0}, 60 * day, "accounts.google.com", false},
	} {
		t.Run(label, func(t *testing.T) {
			r.signedInAt(time.Now(), "google")
			token, refresh := r.connectBoth(r.assemble(scopes))
			access := r.assemble(scopes, func(cfg *Config) { cfg.Reconfirm = reconfirm.NewSchedule(c.every) })
			r.signedInAt(time.Now().Add(-c.at), c.upstream)
			logs.Reset()
			code, body, next := r.renew(refresh)
			if got := r.call(access, token); got != http.StatusOK {
				t.Errorf("手里的访问令牌用到它自己到期：%d", got)
			}
			if !c.refused {
				if code != http.StatusOK || next == "" || strings.Contains(logs.String(), "重新登录") {
					t.Errorf("应当续得成：%d %s", code, body)
				}
				return
			}
			if code != http.StatusBadRequest || !strings.Contains(body, "invalid_grant") {
				t.Errorf("应当被拒：%d %s", code, body)
			}
			if !strings.Contains(logs.String(), "重新登录") || strings.Contains(logs.String(), refresh) {
				t.Errorf("日志里要有原因、没有令牌：%s", logs)
			}
			if _, open := c.every["google"]; open {
				r.signedInAt(time.Now(), "google")
				if code, body, _ := r.renew(refresh); code != http.StatusOK {
					t.Errorf("本人重新登录之后：%d %s", code, body)
				}
			}
		})
	}
}

// 该确认而没确认的时候，也连不上新的；没记过什么时候登录的按不知道算
func TestAllow_NeedsARecentConfirmation(t *testing.T) {
	r := newRig(t)
	if _, err := r.db.Conn.Exec(`UPDATE users SET last_login_at = NULL WHERE id = ?`, r.alice); err != nil {
		t.Fatal(err)
	}
	access := r.assemble(scopes, func(c *Config) {
		c.Reconfirm = reconfirm.NewSchedule(map[string]time.Duration{"google": 24 * time.Hour})
	})
	step, err := access.Continue(context.Background(), r.request(), r.alice)
	if err != nil || step.Prompt != nil || !strings.Contains(step.RedirectURL, "error=access_denied") {
		t.Errorf("%+v %v", step, err)
	}
}

// 用密码登录的人不用回哪一家确认
func TestRenewal_LocalMembersAreNotAffected(t *testing.T) {
	r := newRig(t)
	local := &database.User{Username: "bob", Role: 1, Status: 1}
	if err := r.db.LocalAccount.Create(context.Background(), local); err != nil {
		t.Fatal(err)
	}
	r.alice = local.ID
	access := r.assemble(scopes, func(c *Config) {
		c.Reconfirm = reconfirm.NewSchedule(map[string]time.Duration{"google": time.Nanosecond})
	})
	_, refresh := r.connectBoth(access)
	if code, body, _ := r.renew(refresh); code != http.StatusOK {
		t.Errorf("%d %s", code, body)
	}
}
