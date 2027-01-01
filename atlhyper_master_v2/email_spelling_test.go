package atlhyper_master_v2

import (
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/bukahou/akasha/pkg/idp/conformance/fakeupstream"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// 不分大小写只对 A–Z：有的字符按 Unicode 变小写之后是一个英文字母（开尔文 U+212A → k，带点的 İ U+0130 → i），
// 但那是另一个邮箱、另一个域名，不能当成名单上的那个
func TestEmailSpelling_OtherLettersAreOtherAddresses(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	for listed, given := range map[string]string{"kate@example.com": "\u212Aate@example.com", "mike@example.com": "m\u0130ke@example.com", "boss@office.example": "boss@off\u0130ce.example"} {
		id := membershiptest.Listed(t, r.db, listed, 3)
		who := conformance.TestUser{Key: "sub-" + listed, Email: given, Name: "x"}
		r.wantRefused(listed, r.newBrowser().signIn(who, "/slo"), "not_listed")
		if n := r.count(`SELECT COUNT(*) FROM users WHERE id = ? AND registered_at IS NULL`, id); n != 1 {
			t.Errorf("%s 那一行不该被占走", listed)
		}
	}
	upper := conformance.TestUser{Key: "sub-kate", Email: "KATE@Example.COM", Name: "Kate"}
	if l := r.newBrowser().signIn(upper, "/slo"); l.Get("ok") != "1" {
		t.Errorf("A–Z 不分大小写：%v", l.Values)
	}
}

// 信任的域名同一个比法
func TestEmailSpelling_TrustedDomain(t *testing.T) {
	up, front := fakeupstream.New(t), &unverifiedUpstream{}
	front.unverified.Store(true)
	corp := fakeProvider("corp", up)
	corp.Issuer, corp.TrustedDomains = front.serve(t, up.URL), config.DomainList{"bank.example"}
	r := newExternalLoginRig(t, withProviders(corp))
	r.waitButtons("corp Corp 能用")
	membershiptest.Listed(t, r.db, "boss@bank.example", 3)
	via := func(email string) landing {
		return r.newBrowser().via("corp", up, conformance.TestUser{Key: "sub-boss", Email: email, Name: "x"}, "/slo")
	}
	if l := via("boss@ban\u212A.example"); l.Get("ok") == "1" {
		t.Error("另一个域名，没有写进信任的")
	}
	if l := via("Boss@BANK.example"); l.Get("ok") != "1" {
		t.Errorf("A–Z 不分大小写：%v", l.Values)
	}
}

// 从聊天软件、通讯录里复制来的邮箱常带着看不见的字符：加进名单的是去掉之后的那个，本人进得来
func TestEmailSpelling_InvisibleCharacters(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	for what, email := range map[string]string{"零宽空格": "alice\u200b@example.com\u200b", "方向标记": "\u202aalice@example.com\u202c", "软连字符": "al\u00adice@exam\u00adple.com", "两头的不换行空格": "\u00a0alice@example.com\u00a0"} {
		added := ops.post("/api/v2/user/add", admin.AddMembersRequest{Emails: []string{email}, Role: 1}).want(what, 200, "")
		if !strings.Contains(added.raw, `"email":"alice@example.com","result":"added"`) {
			t.Errorf("%s：%s", what, added.raw)
		}
		if l := r.newBrowser().signIn(conformance.TestUser{Key: "sub-" + what, Email: "alice@example.com", Name: "Alice"}, "/slo"); l.Get("ok") != "1" {
			t.Errorf("%s：本人来是 %v", what, l.Values)
		}
		r.exec(`UPDATE users SET email = NULL WHERE email = 'alice@example.com'`) // 让出来给下一种
	}
}
