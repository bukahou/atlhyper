// user_roster.go 成员名单：加成员，改邮箱（邮箱不变就是让他重新注册）。

package admin

import (
	"context"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// AddMembersRequest 把几个邮箱加进名单，都是这一级
type AddMembersRequest struct {
	Emails []string `json:"emails"`
	Role   int      `json:"role"` // 1–3；没填是 0，不合格
}

// Add 加成员
// POST /api/v2/user/add
func (h *UserHandler) Add(w http.ResponseWriter, r *http.Request) {
	var req AddMembersRequest
	if !decode(w, r, &req) {
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", emailsLabel(req.Emails))
	results, err := h.opsSvc.AddMembers(r.Context(), operatorOf(r), req.Emails, req.Role)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	auditAdded(r.Context(), results)
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "加好了", "data": results})
}

// 一个都没加上的原因代码（审计页有各自的说法）
const (
	reasonMemberListed       = "member_listed"        // 都已经在名单里（或另有几个不是邮箱）
	reasonMemberEmailInvalid = "member_email_invalid" // 都不是邮箱
)

// auditAdded 审计的对象只写真的加上了的，照名单上的写法；一个都没加上的记成没做成，对象是想加的那几个。
// 响应总是 200：逐个的结果在里面，从状态码看不出加上了没有
func auditAdded(ctx context.Context, results []model.MemberAdded) {
	var added, tried []string
	reason := reasonMemberEmailInvalid
	for _, one := range results {
		tried = append(tried, one.Email)
		switch one.Result {
		case model.MemberAddedNew:
			added = append(added, one.Email)
		case model.MemberAlreadyListed:
			reason = reasonMemberListed
		}
	}
	if len(added) == 0 {
		middleware.RecordAuditTarget(ctx, "", emailsLabel(tried))
		middleware.RecordAuditOutcome(ctx, false)
		middleware.RecordAuditReason(ctx, reason)
		return
	}
	middleware.RecordAuditTarget(ctx, "", emailsLabel(added))
}

// emailsLabel 审计的对象：第一个，与另外还有几个（全部的在请求内容里）
func emailsLabel(emails []string) string {
	switch len(emails) {
	case 0:
		return ""
	case 1:
		return emails[0]
	}
	return emails[0] + " +" + strconv.Itoa(len(emails)-1)
}

// ChangeEmailRequest 改一个人的邮箱；与现在的一样 = 让他重新注册
type ChangeEmailRequest struct {
	UserID int64  `json:"userId"`
	Email  string `json:"email"`
}

// auditEmailChange 审计写明从哪个改到哪个；一样的是让他重新注册，另记一种
func auditEmailChange(ctx context.Context, was, typed string) {
	now, _ := membership.ParseEmail(typed)
	if now == was {
		middleware.RecordAuditAs(ctx, database.AuditActionReregister, "user")
		middleware.RecordAuditDetail(ctx, map[string]string{"email": was})
		return
	}
	middleware.RecordAuditDetail(ctx, database.EmailChange{From: was, To: now})
}

// ChangeEmail 改邮箱：登录方式清掉、登录全部退出，他用新邮箱重新注册，记录与等级留着
// POST /api/v2/user/change-email
func (h *UserHandler) ChangeEmail(w http.ResponseWriter, r *http.Request) {
	var req ChangeEmailRequest
	if !decode(w, r, &req) {
		return
	}
	member := h.auditedMember(w, r, req.UserID)
	if member == nil {
		return
	}
	auditEmailChange(r.Context(), member.Email, req.Email)
	if err := h.opsSvc.ChangeMemberEmail(r.Context(), operatorOf(r), req.UserID, req.Email); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "改好了，他要用这个邮箱重新注册")
}
