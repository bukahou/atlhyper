package externallogin

import (
	"context"
	"net/http"

	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master_v2/database"
)

// 第一次用外部账号登录的人要管理员批准才进得来。
//
// 账号在第一次来时就建好，状态写在同一条插入里（accounts.go 的 CreateUserWithIdentity）；之后每次来都重新看状态。
// ⛔ 不拿「这次是不是新建的」决定给不给进：建好之后、说明之前出错的，下一次来它就不是新建的了

// 本系统自己的几种没让进来的原因；其余的是内核的（federation.Reason*）
const (
	ReasonApplied           = "applied"             // 第一次来：申请已经提交，等管理员批准
	ReasonAwaitingApproval  = "awaiting_approval"   // 又来了一次，还没有批准
	ReasonRejected          = "rejected"            // 申请没有通过
	ReasonTooManyApplicants = "too_many_applicants" // 等批准的人已经满了，没有建号
)

// Reasons 页面会收到的全部原因码，次序同规格的 ExternalLoginFailureReason
func Reasons() []string {
	return []string{federation.ReasonCancelled, federation.ReasonState, federation.ReasonUpstream, federation.ReasonUnavailable,
		federation.ReasonBanned, federation.ReasonNotAdmitted, federation.ReasonInternal,
		ReasonApplied, ReasonAwaitingApproval, ReasonRejected, ReasonTooManyApplicants}
}

// visit 这一次登录里建号那一步知道、而内核不往回交的
type visit struct {
	tooMany     bool                       // 等批准的人满了，没有建号
	preapproval *database.PreapprovedEmail // 建号时用掉的那一条预先批准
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

// approved 他现在进不进得来；还在等、而邮箱在预先批准的名单里的，当场放进来（user 随之改成启用）
func (m *ExternalLogin) approved(ctx context.Context, user *database.User, s federation.UpstreamSignIn) (bool, error) {
	used := visitOf(ctx).preapproval
	if user.Status == database.UserStatusWaiting && s.Identity.EmailVerified && s.Identity.Email != "" {
		var err error
		if used, err = m.cfg.Applicants.UsePreapproval(ctx, user.ID, s.Identity.Email); err != nil {
			return false, err
		}
		if used != nil {
			user.Status, user.Role = database.UserStatusActive, used.Role
		}
	}
	if used != nil {
		log.InfoContext(ctx, "预先批准的人第一次进来", "user_id", user.ID, "role", used.Role, "approved_by", used.AddedByID)
		m.cfg.Recorder.Preapproved(ctx, user, used)
	}
	return !user.IsApplicant(), nil
}

// turnAway 还没批准、没有通过：不给会话、不写登录的 Cookie，带着原因回页面
func (m *ExternalLogin) turnAway(w http.ResponseWriter, r *http.Request, user *database.User, s federation.UpstreamSignIn) {
	ctx := r.Context()
	if err := m.cfg.Applicants.RecordAttempt(ctx, user.ID); err != nil {
		log.WarnContext(ctx, "没记下他最近一次来的时间", "user_id", user.ID, "err", err)
	}
	reason := ReasonAwaitingApproval
	switch {
	case user.Status == database.UserStatusRejected:
		reason = ReasonRejected
	case s.Created: // 只用来选说法
		reason = ReasonApplied
	}
	log.InfoContext(ctx, "外部登录的人还没有批准，没让进来", "user_id", user.ID, "provider", s.Upstream, "reason", reason)
	if reason == ReasonApplied {
		m.cfg.Recorder.Applied(ctx, user)
	} else {
		m.cfg.Recorder.Refused(ctx, user, reason)
	}
	m.tellWhichAccount(w, user)
	redirectFailed(w, r, reason, s.Next)
}
