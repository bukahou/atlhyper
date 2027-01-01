package externallogin

import (
	"context"
	"errors"
	"net/http"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// 用外部账号登录的，进得来进不来只看成员名单。
//
// 第一次来：邮箱信得过、名单里有还没注册的那一行，就占住它（accounts.go 的 CreateUserWithIdentity）。
// 以后来：按上游给的编号认人，再核对这次的邮箱与名单上的（recheckEmail）。内核先看账号能不能用、再刷新资料，所以
// ⛔ 「邮箱对不上」不能算进交给它的 Enabled：算进去之后资料不再刷新，把新邮箱加进名单也回不来

// 本系统自己的几种没让进来的原因；其余的是内核的（federation.Reason*）
const (
	ReasonNotListed              = string(membership.NotListed)              // 不在成员名单里
	ReasonRegisteredWithPassword = string(membership.RegisteredWithPassword) // 这个邮箱已经注册过，用的是口令
	ReasonRegisteredWithExternal = string(membership.RegisteredWithExternal) // 这个邮箱已经注册过，用的是别的外部账号；是哪一家见 registeredWithKey
	ReasonEmailChanged           = "email_changed"                           // 在那边换了邮箱，新的不在名单里：以前的登录与连着的程序都断了
)

// Reasons 页面会收到的全部原因码，次序同规格的 ExternalLoginFailureReason
func Reasons() []string {
	return []string{federation.ReasonCancelled, federation.ReasonState, federation.ReasonUpstream, federation.ReasonUnavailable,
		federation.ReasonBanned, federation.ReasonNotAdmitted, federation.ReasonInternal,
		ReasonNotListed, ReasonRegisteredWithPassword, ReasonRegisteredWithExternal, ReasonEmailChanged}
}

// 审计里记的：邮箱对不上，而以前的登录、连着的程序没断干净（页面上说服务端出错，再登录一次会接着断）
const (
	auditSessionsKept = "sessions_kept"
	auditProgramsKept = "programs_kept"
)

// visit 这一次登录里知道、而内核不往回交的：第一次来的是谁，名单为什么不放他进来
type visit struct {
	newcomer *account.UpstreamIdentity
	refused  *membership.Refused
}

type visitKey struct{}

func withVisit(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitKey{}, &visit{})
}

// visitOf 不是从 Finish 进来的（测试直接调账号存储）给一个没有人看的
func visitOf(ctx context.Context) *visit {
	if v, ok := ctx.Value(visitKey{}).(*visit); ok {
		return v
	}
	return &visit{}
}

// refusal 名单不放他进来：页面要的原因码，与当时用的是哪一家
func (v *visit) refusal() (reason, registeredWith string) {
	if v.refused.Reason == membership.Disabled {
		return federation.ReasonBanned, ""
	}
	return string(v.refused.Reason), v.refused.Upstream
}

// recheckEmail 以前注册过的人每次登录都核对：对方这次给的邮箱和名单上他那一行的。返回没让进来的原因（给页面的、记审计的），空 = 进。
// 不一样时，名单里有新邮箱的、还没注册的那一行就并回来（user 随之改）；没有就退出他的全部登录、断开连着的程序
func (m *ExternalLogin) recheckEmail(ctx context.Context, user *database.User, s federation.UpstreamSignIn) (reason, audited string) {
	email := database.NormalizeEmail(s.Identity.Email)
	switch {
	case email == database.NormalizeEmail(user.Email):
		return "", ""
	case email == "" && s.Identity.ProfileIncomplete: // 这次没取到，不知道换没换：不放他进来，也不动他以前的登录
		log.WarnContext(ctx, "这次没能从上游取到邮箱，核对不了，没让进来", "user_id", user.ID, "provider", s.Upstream)
		return federation.ReasonUpstream, federation.ReasonUpstream
	case m.emailTrusted(s.Upstream, s.Identity):
		var joined *membership.Rejoined
		err := m.cfg.Members.InTx(ctx, func(on database.Queryer) (err error) {
			joined, err = m.cfg.Members.Rejoin(ctx, on, user.ID, email)
			return err
		})
		if err != nil {
			log.ErrorContext(ctx, "上游的邮箱换了，没能查名单", "user_id", user.ID, "err", err)
			return federation.ReasonInternal, federation.ReasonInternal
		}
		if joined != nil {
			log.InfoContext(ctx, "上游的邮箱换了，新的在名单里：并回原来的账号", "user_id", user.ID, "was", user.Role, "role", joined.Role)
			joined.Was, user.Email, user.Role = user.Email, email, joined.Role
			m.cfg.Recorder.Rejoined(ctx, user, joined)
			return "", ""
		}
	}
	return m.expel(ctx, user)
}

// expel 邮箱对不上名单：退出他的全部登录、断开连着的程序。没做干净的⛔ 不说成已经退出：记下来、当服务端出错回，他再来一次会接着做
func (m *ExternalLogin) expel(ctx context.Context, user *database.User) (reason, audited string) {
	err := m.cfg.SignOut(ctx, user.ID)
	if err == nil {
		log.WarnContext(ctx, "上游的邮箱换了，新的不在名单里：他的登录与连着的程序都断了", "user_id", user.ID)
		return ReasonEmailChanged, ReasonEmailChanged
	}
	log.ErrorContext(ctx, "上游的邮箱换了，新的不在名单里，但他以前的登录或连着的程序没断干净", "user_id", user.ID, "err", err)
	if sessions := (*model.SessionsKept)(nil); errors.As(err, &sessions) {
		return federation.ReasonInternal, auditSessionsKept
	}
	return federation.ReasonInternal, auditProgramsKept
}

// stillHis 建好会话之后再看一眼：这个外部身份还是不是他的。核对完、会话写进去之前，管理员可能刚好让他重新注册，
// 那时这条会话还不在，作废不到它；留着的话，以前的人就登录着一个已经归别的邮箱的账号
func (m *ExternalLogin) stillHis(ctx context.Context, userID int64, id account.UpstreamIdentity) bool {
	identity, err := m.cfg.Accounts.FindIdentity(ctx, id.Provider, id.Subject)
	if err == nil && identity != nil && identity.UserID == userID {
		return true
	}
	log.WarnContext(ctx, "登录期间他的登录方式被清掉了，这次登录不算", "user_id", userID, "err", err)
	if err := m.cfg.SignOut(ctx, userID); err != nil {
		log.ErrorContext(ctx, "刚建的登录没有收回", "user_id", userID, "err", err)
	}
	return false
}

// heldCookies 建会话那一步写的 Cookie 先收在这里，核对完再交出去
type heldCookies struct{ header http.Header }

func (h heldCookies) Header() http.Header       { return h.header }
func (heldCookies) Write(p []byte) (int, error) { return len(p), nil }
func (heldCookies) WriteHeader(int)             {}

func (h heldCookies) release(w http.ResponseWriter) {
	for _, cookie := range h.header.Values("Set-Cookie") {
		w.Header().Add("Set-Cookie", cookie)
	}
}
