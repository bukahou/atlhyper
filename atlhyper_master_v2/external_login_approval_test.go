package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger/loggertest"
)

// preapprove 把一个邮箱加进预先批准的名单
func (r *externalLoginRig) preapprove(email string, role int) {
	r.t.Helper()
	if err := r.db.Preapproved.Add(context.Background(), &database.PreapprovedEmail{Email: email, Role: role, AddedByID: 1, AddedBy: "ops"}); err != nil {
		r.t.Fatal(err)
	}
}

// admissions 谁在等、谁没有通过、名单上有谁
func (r *externalLoginRig) admissions() *model.Admissions {
	r.t.Helper()
	view, err := r.service.GetAdmissions(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

// auditCount 等到至少写了 atLeast 条审计之后，某个动作有几条
func (r *externalLoginRig) auditCount(action string, atLeast int) int {
	n := 0
	for _, entry := range r.audits(atLeast) {
		if entry.Action == action {
			n++
		}
	}
	return n
}

func (r *externalLoginRig) count(query string, args ...any) (n int) {
	r.t.Helper()
	if err := r.db.Conn.QueryRow(query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// wantRefused 没让进来：原因对，没有登录、没有登录的 Cookie，next 还带着
func (r *externalLoginRig) wantRefused(what string, l landing, reason string) {
	r.t.Helper()
	if l.Get("error") != reason || l.Get("ok") != "" || l.Get("next") != "/slo" || len(l.Values) != 2 || l.refresh != "" {
		r.t.Errorf("%s：%v（%s = %q），want %s", what, l.Values, handler.SessionCookieName, l.refresh, reason)
	}
}

// 不在名单里的人从头走一遍：第一次来是申请、再来说还没批准，都没有登录；管理员批准、给 2 级之后再来就进来了，是 2 级。
// 审计各一条，写得清谁对谁、给了几级
func TestApproval_ApplyThenApproved(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	for i, want := range []string{"applied", "awaiting_approval", "awaiting_approval"} {
		if _, err := r.db.Conn.Exec(`UPDATE users SET last_attempt_at = created_at, created_at = '2026-12-01T00:00:00Z' WHERE kind = 'social'`); err != nil {
			t.Fatal(err)
		}
		r.wantRefused(fmt.Sprintf("第 %d 次来", i+1), r.newBrowser().signIn(aliceUpstream, "/slo"), want)
	}
	if n := r.count(`SELECT COUNT(*) FROM auth_sessions WHERE upstream IS NOT NULL`); n != 0 {
		t.Errorf("还没批准就建了 %d 条登录", n)
	}

	var list struct{ Data model.Admissions }
	ops.send(http.MethodGet, "/api/v2/user/applicants", "").want("列表", 200, "").into(&list)
	if len(list.Data.Waiting) != 1 || len(list.Data.Rejected) != 0 {
		t.Fatalf("%+v", list.Data)
	}
	who := list.Data.Waiting[0]
	if who.Name != "Alice (google)" || who.Email != aliceUpstream.Email || !who.EmailVerified || who.Upstream != "google" || who.AppliedAt != "2026-12-01T00:00:00Z" || who.LastAttemptAt <= who.AppliedAt {
		t.Errorf("待批准的一行 %+v", who)
	}
	if members := ops.members(); len(members) != 1 {
		t.Errorf("还没批准的混在成员里了：%v", members)
	}

	ops.post("/api/v2/user/applicants/approve", map[string]any{"userId": who.ID, "seen": "waiting", "role": 2}).want("批准", 200, "")
	access, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo"))
	if me.Level != 2 || me.User.ID != who.ID || me.User.Name != "Alice (google)" {
		t.Errorf("批准之后 %+v %+v", me, me.User)
	}
	if code := r.getJSON("/api/v2/user/list", access, nil); code != http.StatusForbidden {
		t.Errorf("2 级不能管用户：%d", code)
	}
	if len(ops.members()) != 2 || len(r.admissions().Waiting) != 0 {
		t.Error("批准之后是成员，不在待批准里了")
	}

	// ops 登录 + 申请 + 两次没让进 + 批准 + 登录进来
	var applied, approved, refused int
	for _, entry := range r.audits(6) {
		switch {
		case entry.Action == "apply" && entry.Resource == "application" && entry.Success && entry.Username == "Alice (google)" && entry.UserID == who.ID:
			applied++
		case entry.Action == "approve" && entry.Resource == "application" && entry.Success && entry.Username == "ops" && entry.Target != nil && entry.Target.Name == "Alice (google)" && strings.Contains(entry.RequestBody, `"role":2`):
			approved++
		case entry.Action == "login" && !entry.Success && entry.ErrorMessage == "awaiting_approval" && entry.Username == "Alice (google)":
			refused++
		}
	}
	if applied != 1 || approved != 1 || refused != 2 {
		t.Errorf("审计：申请 %d、批准 %d、没让进 %d", applied, approved, refused)
	}
}

// 拒绝：再来说没有通过，加进预先批准的名单也不放行；删掉之后再来是一次新的申请；没通过的能改成批准
func TestApproval_RejectedThenDeletedOrApproved(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	come := func(what, want string) {
		t.Helper()
		r.wantRefused(what, r.newBrowser().signIn(aliceUpstream, "/slo"), want)
	}

	come("第一次来", "applied")
	first := r.admissions().Waiting[0].ID
	ops.post("/api/v2/user/applicants/delete", map[string]any{"userId": first}).want("在等的不能删", 409, "applicant_changed")
	ops.post("/api/v2/user/applicants/reject", map[string]any{"userId": first}).want("拒绝", 200, "")
	come("拒绝之后", "rejected")
	r.preapprove(aliceUpstream.Email, 1)
	come("没通过的人，名单不放行", "rejected")
	if view := r.admissions(); len(view.Rejected) != 1 || len(view.Waiting) != 0 || len(view.Preapproved) != 1 {
		t.Errorf("%+v", view)
	}

	ops.post("/api/v2/user/applicants/delete", map[string]any{"userId": first}).want("删掉", 200, "")
	if n := r.count(`SELECT (SELECT COUNT(*) FROM users WHERE kind = 'social') + (SELECT COUNT(*) FROM user_identities)`); n != 0 {
		t.Errorf("删掉之后还留着 %d 行", n)
	}
	if err := r.applicants.RemovePreapproval(context.Background(), aliceUpstream.Email); err != nil {
		t.Fatal(err)
	}
	come("删掉之后再来", "applied")
	second := r.admissions().Waiting[0].ID
	if second <= first {
		t.Errorf("编号 %d 给过别人，又给了新的申请 %d", first, second)
	}

	ops.post("/api/v2/user/applicants/reject", map[string]any{"userId": second}).want("再拒绝", 200, "")
	ops.post("/api/v2/user/applicants/approve", map[string]any{"userId": second, "seen": "waiting", "role": 1}).want("页面上看到的还是待批准", 409, "applicant_changed")
	ops.post("/api/v2/user/applicants/approve", map[string]any{"userId": second, "seen": "rejected", "role": 1}).want("改成批准", 200, "")
	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo")); me.Level != 1 || me.User.ID != second {
		t.Errorf("改成批准之后 %+v", me)
	}
}

// 预先批准的名单：上游说验证过的邮箱，第一次来直接进来、名单上的等级，用过就没了；没验证过的照样要批准。
// 已经在等的人，加进名单之后下一次登录就进来
func TestApproval_Preapproved(t *testing.T) {
	r, upstream := newUnverifiedRig(t)
	r.waitAvailable(true)
	r.preapprove("Alice@Example.COM", 2)
	r.preapprove(bobUpstream.Email, 1)

	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo")); me.Level != 2 {
		t.Errorf("名单里的人 %+v", me)
	}
	upstream.unverified.Store(true)
	r.wantRefused("邮箱没验证过", r.newBrowser().signIn(bobUpstream, "/slo"), "applied")
	r.wantRefused("还是没验证过", r.newBrowser().signIn(bobUpstream, "/slo"), "awaiting_approval")
	upstream.unverified.Store(false)
	view := r.admissions()
	if len(view.Preapproved) != 1 || view.Preapproved[0].Email != bobUpstream.Email || len(view.Waiting) != 1 || view.Waiting[0].EmailVerified {
		t.Fatalf("用掉的只有 alice 那一条：%+v", view)
	}
	if _, me := r.me(r.newBrowser().signIn(bobUpstream, "/slo")); me.Level != 1 || me.User.ID != view.Waiting[0].ID {
		t.Errorf("在等的人，上游说验证过之后进来：%+v", me)
	}
	if view := r.admissions(); len(view.Preapproved)+len(view.Waiting) != 0 {
		t.Errorf("都用掉了：%+v", view)
	}

	approvals := map[string]string{}
	for _, entry := range r.audits(6) {
		if entry.Action == "approve" && entry.Source == database.AuditSourceSystem && entry.Success {
			approvals[entry.Target.Name] = entry.RequestBody
		}
	}
	if len(approvals) != 2 || approvals["Alice (google)"] != `{"role":2,"preapprovedBy":"ops"}` || approvals["Bob (google)"] != `{"role":1,"preapprovedBy":"ops"}` {
		t.Errorf("按名单放行的审计 %v", approvals)
	}
}

// 名单里的人成了成员之后被删掉再来：名单已经用掉了，要重新申请
func TestApproval_PreapprovalWorksOnce(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	r.preapprove(aliceUpstream.Email, 1)
	_, me := r.me(r.newBrowser().signIn(aliceUpstream, ""))
	if err := r.db.User.Delete(context.Background(), me.User.ID); err != nil {
		t.Fatal(err)
	}
	r.wantRefused("删掉再来", r.newBrowser().signIn(aliceUpstream, "/slo"), "applied")
}

// 等批准的满了：新来的说「申请的人太多」、不建号；已经在等的照旧说还没批准，预先批准的照样进来；空出一个又能申请
func TestApproval_TooManyWaiting(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	r.wantRefused("第一个", r.newBrowser().signIn(aliceUpstream, "/slo"), "applied")
	for i := 1; i < database.MaxWaitingApplicants; i++ {
		if _, err := r.db.SocialAccount.CreateApplicant(context.Background(), &database.SocialUser{InternalID: fmt.Sprintf("k-%d", i)}, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	_, logs := loggertest.CaptureExport(t)
	r.wantRefused("第 101 个", r.newBrowser().signIn(bobUpstream, "/slo"), "too_many_applicants")
	if strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("满了不是出错：%s", logs)
	}
	r.wantRefused("已经在等的", r.newBrowser().signIn(aliceUpstream, "/slo"), "awaiting_approval")
	if n := r.count(`SELECT COUNT(*) FROM users`); n != database.MaxWaitingApplicants {
		t.Errorf("库里有 %d 个人", n)
	}
	carol := conformance.TestUser{Key: "sub-carol", Email: "carol@example.com", Name: "Carol"}
	r.preapprove(carol.Email, 1)
	if _, me := r.me(r.newBrowser().signIn(carol, "")); me.Level != 1 {
		t.Errorf("预先批准的不占名额：%+v", me)
	}
	if err := r.applicants.RejectApplicant(context.Background(), r.admissions().Waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	r.wantRefused("空出一个", r.newBrowser().signIn(bobUpstream, "/slo"), "applied")
}

// 几个浏览器一起第一次登录、不在名单里：只建一个等批准的，只有一次说「申请已提交」，审计也只有一条申请
func TestApproval_ConcurrentFirstVisits(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	const browsers = 6
	results := make([]landing, browsers)
	callbacks, bs := make([]string, browsers), make([]*browser, browsers)
	for i := range browsers {
		bs[i] = r.newBrowser()
		callbacks[i] = bs[i].callbackAs(bs[i].begin("/slo"), aliceUpstream)
	}
	var wg sync.WaitGroup
	for i := range browsers {
		wg.Go(func() { results[i] = bs[i].finish(callbacks[i]) })
	}
	wg.Wait()
	reasons := map[string]int{}
	for _, l := range results {
		reasons[l.Get("error")]++
		if l.refresh != "" {
			t.Errorf("有一次登录进来了：%v", l.Values)
		}
	}
	if reasons["applied"] != 1 || reasons["awaiting_approval"] != browsers-1 || len(r.admissions().Waiting) != 1 {
		t.Errorf("%v，在等的 %d 个", reasons, len(r.admissions().Waiting))
	}
	if n := r.auditCount("apply", browsers); n != 1 {
		t.Errorf("申请记了 %d 条", n)
	}
}

// 放了 30 天没处理的清掉，连同外部身份，各记一条审计，编号不再给别人；没到的、没通过的、成员不动
func TestApproval_ExpiredApplicationsAreCleared(t *testing.T) {
	r := newExternalLoginRig(t)
	ctx := context.Background()
	apply := func(name string, age time.Duration) int64 {
		t.Helper()
		u := &database.SocialUser{InternalID: "k-" + name, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: name}}
		if _, err := r.db.SocialAccount.CreateApplicant(ctx, u, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: name}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.db.Conn.Exec(`UPDATE users SET created_at = ? WHERE id = ?`, database.Stamp(time.Now().Add(-age)), u.ID); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	const day = 24 * time.Hour
	member := r.member(bobUpstream, 1)
	rejected := apply("Rejected", 90*day)
	if err := r.applicants.RejectApplicant(ctx, rejected); err != nil {
		t.Fatal(err)
	}
	fresh, old := apply("Fresh", 29*day), apply("Old", 31*day)
	purgeOnce(ctx, []retentionJob{{name: "没人处理的申请", keep: model.ApplicationExpiresInDays * day, purge: r.applicants.ExpireApplications}}, time.Now())

	for id, want := range map[int64]int{member: 1, rejected: 1, fresh: 1, old: 0} {
		if n := r.count(`SELECT COUNT(*) FROM users WHERE id = ?`, id); n != want {
			t.Errorf("编号 %d 剩 %d 行，want %d", id, n, want)
		}
		if n := r.count(`SELECT COUNT(*) FROM user_identities WHERE user_id = ?`, id); n != want {
			t.Errorf("编号 %d 的外部身份剩 %d 行，want %d", id, n, want)
		}
	}
	logs := r.audits(1)
	if len(logs) != 1 || logs[0].Action != "expire" || logs[0].Resource != "application" || logs[0].Source != database.AuditSourceSystem || logs[0].Target.Name != "Old (google)" {
		t.Errorf("审计 %+v", logs)
	}
	if next := apply("Next", 0); next <= old {
		t.Errorf("清掉的编号 %d 又给了 %d", old, next)
	}
}

// 「只有这些人能来申请」与名单是两回事：不在里面的直接拒绝、不建号，加进预先批准的名单也不行；在里面的照样要批准
func TestApproval_AllowListIsNotApproval(t *testing.T) {
	r := newExternalLoginRig(t, func(c *config.AppConfig) { c.OIDC.AllowedDomains = config.DomainList{"example.com"} })
	r.waitAvailable(true)
	r.preapprove(bobUpstream.Email, 1)
	r.wantRefused("不在里面", r.newBrowser().signIn(bobUpstream, "/slo"), "not_admitted")
	r.wantRefused("在里面", r.newBrowser().signIn(aliceUpstream, "/slo"), "applied")
	if n := r.count(`SELECT COUNT(*) FROM users`); n != 1 {
		t.Errorf("建了 %d 个账号", n)
	}
}

// 加名单时说这个邮箱进不来的，真的进不来；没这样说的都进得来，配置改之前就在等批准的人也是
func TestApproval_PreapproveTellsWhoStaysOutside(t *testing.T) {
	r := newLocalRig(t, func(c *config.AppConfig) { c.OIDC.AllowedDomains = config.DomainList{"example.com"} })
	r.waitAvailable(true)
	carol := conformance.TestUser{Key: "sub-carol", Email: "carol@example.org", Name: "Carol"}
	waiting := &database.SocialUser{InternalID: "key-carol", Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: carol.Name, Email: carol.Email, EmailVerified: true}}
	if _, err := r.db.SocialAccount.CreateApplicant(context.Background(), waiting, &database.SocialIdentity{Issuer: r.up.URL, Subject: carol.Key}); err != nil {
		t.Fatal(err)
	}
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	for _, c := range []struct {
		who     conformance.TestUser
		outside bool
	}{{bobUpstream, true}, {aliceUpstream, false}, {carol, false}} {
		var added struct{ Data model.PreapprovalAdded }
		ops.post("/api/v2/user/preapproved/add", map[string]any{"email": c.who.Email, "role": 1}).want("加进名单", 200, "").into(&added)
		if added.Data.OutsideAllowList != c.outside {
			t.Errorf("%s：%+v", c.who.Email, added.Data)
		}
		landed := r.newBrowser().signIn(c.who, "/slo")
		if c.outside {
			r.wantRefused("说了进不来的", landed, "not_admitted")
		} else if _, me := r.me(landed); me.Level != 1 {
			t.Errorf("%s 进来是 %d 级", c.who.Email, me.Level)
		}
	}
}

// 没让进来的人看得到用的是哪个账号：只给他这一个浏览器、只给一次；名字与邮箱不在地址里、不在日志里
func TestApproval_TellsWhichAccountOnce(t *testing.T) {
	_, logs := loggertest.CaptureExport(t)
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	b := r.newBrowser()
	resp, to := b.get(b.callbackAs(b.begin("/slo"), aliceUpstream))
	if address := to.String(); strings.Contains(address, "Alice") || strings.Contains(address, "alice") {
		t.Errorf("地址里有名字或邮箱：%s", address)
	}
	var told *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "atlhyper_refused_account" {
			told = c
		}
	}
	if told == nil || !told.HttpOnly || !told.Secure || told.SameSite != http.SameSiteStrictMode || told.Path != "/api/v2/auth/refused-account" || told.MaxAge <= 0 || told.MaxAge > 600 {
		t.Fatalf("Cookie %+v", told)
	}
	ask := func(c *http.Cookie) (string, *http.Response) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, r.base+"/api/v2/auth/refused-account", nil)
		if c != nil {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var body struct{ Data json.RawMessage }
		if err := json.Unmarshal(raw, &body); err != nil || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%v %v", err, resp.Header)
		}
		return string(body.Data), resp
	}
	who, answered := ask(told)
	if who != `{"name":"Alice","email":"alice@example.com","provider":"Google"}` {
		t.Errorf("用的账号 %s", who)
	}
	if cleared := answered.Cookies(); len(cleared) != 1 || cleared[0].MaxAge != -1 || cleared[0].Value != "" || cleared[0].Path != told.Path {
		t.Errorf("取过一次就清掉：%+v", cleared)
	}
	for _, c := range []*http.Cookie{nil, {Name: told.Name, Value: "not-base64!"}} {
		if who, _ := ask(c); who != "null" {
			t.Errorf("没有时是 null：%s", who)
		}
	}
	if text := logs.String(); !strings.Contains(text, "没让进来") || strings.Contains(text, "Alice") || strings.Contains(text, aliceUpstream.Email) {
		t.Errorf("日志里有名字或邮箱，或连该有的都没有：%s", text)
	}
}
