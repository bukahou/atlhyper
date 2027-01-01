package programaccess

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// reconfirmDue 用外部账号登录的人该回那边确认了：他的程序续不了，也连不上新的。看他最近一次用那边登录是什么时候，
// 本人在网页上重新登录一次就又能续
func (m usableMembers) reconfirmDue(user *database.User) bool {
	if user.Kind != database.UserKindSocial {
		return false
	}
	var last time.Time // 没记过 = 不知道
	if user.LastLoginAt != nil {
		last = *user.LastLoginAt
	}
	return m.reconfirm.Due(user.Upstream, last, time.Now())
}

type callKey struct{}

// asCall 标明这是程序拿着访问令牌来调用，不是续期、不是来连接：手里那张用到它自己到期（一小时）。
// 这时拒绝的话，内核回的是「账号不能用」，程序不会去重新连接；续期被拒它才会
func asCall(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callKey{}, true)))
	})
}

func isCall(ctx context.Context) bool { return ctx.Value(callKey{}) != nil }
