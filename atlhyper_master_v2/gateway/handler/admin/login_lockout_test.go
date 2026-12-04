package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/database"
)

// 连续错 5 次锁 15 分钟：锁住期间密码对了也不放行；过了时间能登；不存在的账号回答一样
func TestLogin_LockoutAfterFiveFailures(t *testing.T) {
	h, db, _ := userHandlerOnRealDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("placeholder-right-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.User.Create(context.Background(), &database.User{Username: "alice", PasswordHash: string(hash), Role: 1, Status: 1}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }

	for _, name := range []string{"alice", "nobody"} {
		for i := 1; i <= loginMaxFails; i++ {
			rec := post(h.Login, fmt.Sprintf(`{"username":%q,"password":"placeholder-wrong"}`, name))
			var body LoginFailure
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != http.StatusUnauthorized || body.Code != "bad_credentials" || body.MaxAttempts != loginMaxFails || body.LockMinutes != 15 {
				t.Fatalf("%s 第 %d 次：%d %s", name, i, rec.Code, rec.Body)
			}
			contract.AssertResponse(t, http.MethodPost, "/api/v2/user/login", http.StatusUnauthorized, rec.Body.Bytes(), "retryAfterSeconds")
		}
		rec := post(h.Login, fmt.Sprintf(`{"username":%q,"password":"placeholder-right-pass"}`, name))
		var body LoginFailure
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusTooManyRequests || body.Code != "account_locked" || body.RetryAfterSeconds != 900 || rec.Header().Get("Retry-After") != "900" {
			t.Errorf("%s 锁住后：%d %s %q", name, rec.Code, rec.Body, rec.Header().Get("Retry-After"))
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/user/login", http.StatusTooManyRequests, rec.Body.Bytes(), "maxAttempts", "lockMinutes")
	}

	now = now.Add(loginLockFor + time.Second)
	if rec := post(h.Login, `{"username":"alice","password":"placeholder-right-pass"}`); rec.Code != http.StatusOK {
		t.Errorf("过了锁定时间应能登录：%d %s", rec.Code, rec.Body)
	}
}

// 失败之间隔了 15 分钟以上的从头计；登录成功清零
func TestLoginLockout_Counting(t *testing.T) {
	l := newLoginLockout()
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	for i := 0; i < loginMaxFails-1; i++ {
		l.recordFailure("Bob", t0)
	}
	l.recordFailure("bob", t0.Add(loginLockFor+time.Minute))
	if l.lockedFor("bob", t0.Add(loginLockFor+time.Minute)) != 0 {
		t.Error("隔了 15 分钟以上应从头计")
	}
	for i := 0; i < loginMaxFails-1; i++ {
		l.recordFailure("carol", t0)
	}
	l.reset("carol")
	l.recordFailure("carol", t0)
	if l.lockedFor("carol", t0) != 0 {
		t.Error("登录成功应清零")
	}
}

// 条目满了且都锁着：照样不超过上限，挤掉最早解锁的那条；没锁着的条目优先被挤
func TestLoginLockout_CapWhenAllLocked(t *testing.T) {
	l := newLoginLockout()
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	lockAt := func(name string, at time.Time) {
		for i := 0; i < loginMaxFails; i++ {
			l.recordFailure(name, at)
		}
	}
	for i := 0; i < loginLockoutMaxEntries; i++ {
		lockAt(fmt.Sprintf("u%d", i), t0.Add(time.Duration(i)*time.Millisecond))
	}
	now := t0.Add(time.Minute)
	l.recordFailure("newcomer", now)
	if n := len(l.entries); n > loginLockoutMaxEntries {
		t.Fatalf("全都锁着时条目超过上限：%d", n)
	}
	if l.lockedFor("u0", now) != 0 {
		t.Error("应挤掉最早解锁的 u0")
	}
	if l.lockedFor(fmt.Sprintf("u%d", loginLockoutMaxEntries-1), now) == 0 {
		t.Error("最晚锁上的不该被挤")
	}

	// 有没锁着的条目时先挤它，锁着的都留下
	l.recordFailure("u1", now) // u1 仍锁着，只是多记一次
	l.reset("u2")
	l.recordFailure("u2", t0) // u2 没锁着，且比 newcomer 失败得早
	l.recordFailure("another", now.Add(time.Second))
	if _, ok := l.entries["u2"]; ok {
		t.Error("应先挤没锁着的 u2")
	}
	if l.lockedFor("u1", now) == 0 {
		t.Error("锁着的 u1 不该被挤")
	}
}

// 新建用户不合格：400 FieldError 带 problem 与 params
func TestRegister_RuleProblem(t *testing.T) {
	h, _, _ := userHandlerOnRealDB(t)
	rec := post(h.Register, `{"username":"ops-new","password":"short"}`)
	var body struct {
		Field, Problem string
		Params         map[string]any
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusBadRequest || body.Field != "password" || body.Problem != problemTooShort || body.Params["min"] != float64(passwordMinLen) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/user/register", http.StatusBadRequest, rec.Body.Bytes())
}

// 账号与密码规则
func TestNewUserProblem(t *testing.T) {
	cases := []struct {
		username, password, field, problem string
	}{
		{"ops-wang", "placeholder-long-pass", "", ""},
		{"ab", "placeholder-long-pass", "username", problemTooShort},
		{"Ops", "placeholder-long-pass", "username", problemFormat},
		{"-ops", "placeholder-long-pass", "username", problemFormat},
		{"ops", "short", "password", problemTooShort},
		{"ops-wang-long-name", "ops-wang-long-name", "password", problemSameAsUsername},
	}
	for _, c := range cases {
		p := newUserProblem(c.username, c.password)
		got := [2]string{}
		if p != nil {
			got = [2]string{p.field, p.problem}
		}
		if got != [2]string{c.field, c.problem} {
			t.Errorf("%q/%q：%v，want %s/%s", c.username, c.password, got, c.field, c.problem)
		}
	}
}
