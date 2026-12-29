package atlhyper_master_v2

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
)

// wantAccount want 只写与「本地账号、别的都不能」不同的几样
func wantAccount(t *testing.T, who string, got, want map[string]any) {
	t.Helper()
	all := map[string]any{"canRename": true, "canAddEmail": false, "emailUnconfirmed": false, "suggestedEmail": ""}
	maps.Copy(all, want)
	if !maps.Equal(got, all) {
		t.Errorf("%s：%v，应为 %v", who, got, all)
	}
}

// 「我的账号」能改哪几样由后端说：跟着有没有邮箱、配没配发信、怎么登录走
func TestOwnAccount_WhatCanBeChanged(t *testing.T) {
	r := newMailRig(t)
	r.waitAvailable(true)
	r.member(aliceUpstream, 1)
	ops, bob, social := r.admin(), r.setByMailNew("bob@example.com"), r.tab()
	social.refresh = r.newBrowser().signIn(aliceUpstream, "/").refresh
	social.post("/api/v2/auth/session/refresh", nil).want("换访问令牌", 200, "")
	wantAccount(t, "没有邮箱", ops.account(), map[string]any{"passwordBy": "current", "canAddEmail": true})
	wantAccount(t, "有邮箱", bob.account(), map[string]any{"passwordBy": "code"})
	wantAccount(t, "外部账号", social.account(), map[string]any{"passwordBy": "none", "canRename": false})
	if got := r.tab().account(); got != nil {
		t.Errorf("没登录：%v", got)
	}
	r.useMail(false)
	wantAccount(t, "没有邮箱、没配发信", ops.account(), map[string]any{"passwordBy": "current"})
	wantAccount(t, "有邮箱、没配发信", bob.account(), map[string]any{"passwordBy": "current"})
}

// setByMailNew 名单上新来的一个人，设好密码、登录着
func (r *mailRig) setByMailNew(email string) *webTab {
	r.t.Helper()
	membershiptest.Listed(r.t, r.db, email, 1)
	return r.setByMail(email, alicePassword)
}

func (w *webTab) ownCode() answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/account/password/code", map[string]any{"language": "ja"})
}

func (w *webTab) changeOwn(body map[string]any) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/account/password", body)
}

// 本人凭寄到自己邮箱的码改密码：全部退出，这台也是，连着的外部程序断开，不给新的登录；登录过的设备的凭据换成新的
func TestOwnPassword_ByCode(t *testing.T) {
	base := newProgramRig(t)
	r := withMail(base.externalLoginRig)
	here := r.setByMailNew("alice@example.com")
	there := r.tab()
	there.login("alice@example.com", alicePassword).want("另一个浏览器", 200, "")
	program := base.connect(there, programaccesstest.Web)
	before := here.device

	here.ownCode().want("要码", 202, "")
	mail := r.nextMail("改密码")
	code := sixDigits.FindString(mail.Body)
	if mail.To != "alice@example.com" || mail.Language != "ja" || code == "" {
		t.Fatalf("%+v", mail)
	}
	here.ownCode().want("一分钟之内再要", 429, "rate_limited")
	here.changeOwn(map[string]any{"code": wrongCode(code), "newPassword": newPassword}).want("错码不掉线", 400, "mail_code_invalid")
	here.changeOwn(map[string]any{"code": code, "newPassword": "short"}).want("不合要求", 400, "invalid_params")
	changed := here.changeOwn(map[string]any{"code": code, "newPassword": newPassword}).want("改密码", 200, "")
	if strings.Contains(changed.raw, "accessToken") || !strings.Contains(changed.raw, `"sessionsKept":false`) || !strings.Contains(changed.raw, `"programsKept":false`) || here.refresh != "" {
		t.Errorf("不给新的登录：%s", changed.raw)
	}
	for name, tab := range map[string]*webTab{"改的这台": here, "另一个浏览器": there} {
		tab.send(http.MethodGet, "/api/v2/auth/account/programs", "").want(name, 401, "session_expired")
	}
	program.wantCut("改完密码", programaccesstest.Web)
	if here.device == "" || here.device == before {
		t.Error("登录过的设备的凭据要换成新的")
	}
	r.tab().login("alice@example.com", alicePassword).want("旧密码", 401, "bad_credentials")
	r.tab().login("alice@example.com", newPassword).want("新密码", 200, "")
}

// 该凭哪一样由后端定：给错了、两样都给、都不给，都不改
func TestOwnPassword_WrongProof(t *testing.T) {
	r := newMailRig(t)
	ops, bob := r.admin(), r.setByMailNew("bob@example.com")
	bob.changeOwn(map[string]any{"currentPassword": alicePassword, "newPassword": newPassword}).want("有邮箱的不能凭旧密码", 409, "password_proof_changed")
	ops.changeOwn(map[string]any{"code": "123456", "newPassword": newPassword}).want("没有邮箱的不能凭码", 409, "password_proof_changed")
	ops.ownCode().want("没有邮箱的要不了码", 409, "password_proof_changed")
	for _, body := range []map[string]any{{"newPassword": newPassword}, {"code": "123456", "currentPassword": opsPassword, "newPassword": newPassword}} {
		ops.changeOwn(body).want("恰好给一样", 400, "invalid_params")
	}
	r.useMail(false)
	bob.ownCode().want("没配发信", 409, "password_proof_changed")
	bob.changeOwn(map[string]any{"currentPassword": alicePassword, "newPassword": newPassword}).want("没配发信，凭旧密码", 200, "")
	ops.changeOwn(map[string]any{"currentPassword": opsPassword, "newPassword": newPassword}).want("没有邮箱，凭旧密码", 200, "")
}

// 改自己的名字；用外部账号的改不了
func TestOwnName(t *testing.T) {
	r := newMailRig(t)
	r.member(aliceUpstream, 1)
	bob := r.setByMailNew("bob@example.com")
	if bob.me() != "bob@example.com" {
		t.Errorf("没填名字的写邮箱：%q", bob.me())
	}
	rename := func(tab *webTab, name string) answer {
		return tab.post("/api/v2/auth/account/name", map[string]any{"name": name})
	}
	var problem handler.FieldError
	for name, why := range map[string]string{" \t": "required", strings.Repeat("长", 65): "too_long", "two\nlines": "format", "right\u202eleft": "format",
		"OPS": "taken", "Alice": "taken", "Alice (google)": "reserved", "#1": "reserved", "ops@example.com": "reserved"} {
		rename(bob, name).want("不合格的名字", 400, "invalid_params").into(&problem)
		if problem.Field != "name" || problem.Problem != why {
			t.Errorf("%q：%+v，应为 %s", name, problem, why)
		}
	}
	rename(bob, "  陈一 ").want("改名字", 200, "")
	if bob.me() != "陈一" {
		t.Errorf("改了之后是 %q", bob.me())
	}
	rename(r.tab(), "x").want("没登录", 401, "login_required")
}

// 没有邮箱的账号补一个：先确认是本人，名单里别人的不行；补上之后凭邮箱登录、凭码改密码；这台留着，别处的登录退出
func TestOwnEmail(t *testing.T) {
	r := newMailRig(t)
	ops, there := r.admin(), r.admin()
	membershiptest.Listed(t, r.db, "taken@example.com", 1)
	start := func(tab *webTab, email string) answer {
		return tab.post("/api/v2/auth/account/email/start", map[string]any{"email": email, "language": "en"})
	}
	finish := func(tab *webTab, email, code string) answer {
		return tab.post("/api/v2/auth/account/email/finish", map[string]any{"email": email, "code": code})
	}
	start(ops, "taken@example.com").want("名单里别人的", 409, "email_taken")
	start(ops, "nonsense").want("不像邮箱", 400, "invalid_params")
	r.exec(`UPDATE auth_sessions SET authenticated_at = '2026-01-01T00:00:00Z'`)
	if stale := start(ops, "ops@example.com").want("登录很久了", 403, "reauth_required"); !strings.Contains(stale.raw, `"method":"password"`) {
		t.Errorf("要写明怎么确认：%s", stale.raw)
	}
	ops.post("/api/v2/auth/session/confirm", map[string]any{"password": opsPassword}).want("确认是本人", 200, "")
	start(ops, "Ops@Example.com").want("要码", 202, "")
	mail := r.nextMail("补邮箱")
	code := sixDigits.FindString(mail.Body)
	if mail.To != "ops@example.com" && mail.To != "Ops@example.com" || mail.Language != "en" || code == "" {
		t.Fatalf("%+v", mail)
	}
	finish(ops, "ops@example.com", wrongCode(code)).want("错码", 400, "mail_code_invalid")
	finish(ops, "other@example.com", code).want("不是寄到这个邮箱的", 400, "mail_code_invalid")
	finish(ops, "ops@example.com", code).want("补上", 200, "")
	if ops.me() != "ops" {
		t.Error("这台要留着")
	}
	there.send(http.MethodGet, "/api/v2/auth/account/programs", "").want("别处的退出", 401, "session_expired")
	wantAccount(t, "补上之后", ops.account(), map[string]any{"passwordBy": "code"})
	start(ops, "again@example.com").want("已经有了", 409, "email_already_set")
	r.tab().login("ops@example.com", opsPassword).want("凭邮箱登录", 200, "")
	r.tab().login("ops", opsPassword).want("账号名照样", 200, "")
	r.useMail(false)
	start(there, "x@example.com")
	fresh := r.tab()
	fresh.login("ops", opsPassword).want("登录", 200, "")
	r.exec(`UPDATE users SET email = NULL, email_verified = 0 WHERE username = 'ops'`)
	start(fresh, "x@example.com").want("没配发信", 409, "mail_not_configured")
}

// 要码之后、交码之前，管理员把这个邮箱加进了名单给别人
func TestOwnEmail_TakenInBetween(t *testing.T) {
	r := newMailRig(t)
	ops := r.admin()
	ops.post("/api/v2/auth/account/email/start", map[string]any{"email": "ops@example.com", "language": "zh"}).want("要码", 202, "")
	code := r.nextCode("补邮箱", "ops@example.com")
	membershiptest.Listed(t, r.db, "ops@example.com", 1)
	ops.post("/api/v2/auth/account/email/finish", map[string]any{"email": "ops@example.com", "code": code}).want("被别人占了", 409, "email_taken")
	if n := r.count(`SELECT COUNT(*) FROM users WHERE username = 'ops' AND email IS NULL`); n != 1 {
		t.Error("没补上就不该动")
	}
}
