package atlhyper_master_v2

import (
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/bukahou/akasha/pkg/idp/conformance/fakeupstream"

	"AtlHyper/atlhyper_master/api/gateway/handler/admin"
	"AtlHyper/atlhyper_master/shared/model"
)

// lower 用这条登录把一个人降到 0 级
func (w *webTab) lower(username string) answer {
	w.r.t.Helper()
	role := 0
	return w.post("/api/v2/user/update-role", admin.UpdateRoleRequest{UserID: int64(w.r.count(`SELECT id FROM users WHERE username = ?`, username)), Role: &role})
}

// 至少留一个进得来的管理员：用外部账号、而现在进不来的不算 —— 在那边换了邮箱、新的不在名单里的，那一家已经不开了的。
// 成员页写明他为什么进不来
func TestLastAdmin_ExternalWhoCannotGetIn(t *testing.T) {
	t.Run("在那边换了邮箱", func(t *testing.T) {
		r := newLocalRig(t)
		r.waitAvailable(true)
		r.member(aliceUpstream, 3)
		ops := r.tab()
		ops.login("ops", opsPassword).want("登录", 200, "")
		if row := ops.members()["Alice (google)"]; row.SignInIssue != "" || ops.members()["ops"].LastActiveAdmin {
			t.Errorf("进得来的时候算数：%+v", row)
		}
		r.wantRefused("进不来了", r.newBrowser().signIn(changed(aliceUpstream, "alice@elsewhere.example"), "/slo"), "email_changed")
		members := ops.members()
		if members["Alice (google)"].SignInIssue != model.EmailChangedUpstream || !members["ops"].LastActiveAdmin {
			t.Errorf("%+v\n%+v", members["Alice (google)"], members["ops"])
		}
		ops.lower("ops").want("唯一进得来的管理员把自己降下来", 409, "last_admin")

		if l := r.newBrowser().signIn(aliceUpstream, "/slo"); l.Get("ok") != "1" { // 在那边改回去了
			t.Fatal(l.Values)
		}
		if row := ops.members()["Alice (google)"]; row.SignInIssue != "" {
			t.Errorf("又进得来了：%+v", row)
		}
		ops.lower("ops").want("另外有人进得来", 200, "")
	})
	t.Run("那一家已经不开了", func(t *testing.T) {
		google, corp := fakeupstream.New(t), fakeupstream.New(t)
		r := newLocalRig(t, withProviders(fakeProvider("google", google)))
		r.memberOf("corp", corp, conformance.TestUser{Key: "sub-boss", Email: "boss@example.com", Name: "Boss"}, 3)
		ops := r.tab()
		ops.login("ops", opsPassword).want("登录", 200, "")
		if row := ops.members()["Boss (corp)"]; row.SignInIssue != model.ProviderRemoved {
			t.Errorf("%+v", row)
		}
		ops.lower("ops").want("唯一进得来的管理员把自己降下来", 409, "last_admin")
		r.memberOf("google", google, conformance.TestUser{Key: "sub-dana", Email: "dana@example.com", Name: "Dana"}, 3)
		ops.lower("ops").want("开着的那一家的算数", 200, "")
	})
}
