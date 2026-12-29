package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// ErrBadPreapproval 预先批准的邮箱或等级不合格（*model.InputProblem 的 Kind）
var ErrBadPreapproval = errors.New("预先批准的内容不合格")

// AuditWriter 写一条审计（database.AuditRepository 满足）
type AuditWriter interface {
	Create(ctx context.Context, log *database.AuditLog) error
}

// ApplyLimit 配置里限制的谁能来申请（auth/externallogin.AllowList 满足）
type ApplyLimit interface {
	// Allows 这个邮箱的人能不能来申请；没限制时谁都能
	Allows(email string) bool
}

// ApplicantService 第一次用外部账号登录、要管理员批准的人，与预先批准的邮箱。
//
// 批准给管理员等级、预先批准管理员等级，同给成员管理员等级一样要刚确认过是本人（RecentIdentity）。
// 每一步都带着动手的人看到的状态，期间别人处理过的不再改（database.ErrApplicantChanged）
type ApplicantService struct {
	applicants  database.ApplicantRepository
	preapproved database.PreapprovedEmailRepository
	users       database.UserRepository
	audit       AuditWriter
	identity    RecentIdentity
	limit       ApplyLimit
}

// NewApplicantService 创建 ApplicantService
func NewApplicantService(applicants database.ApplicantRepository, preapproved database.PreapprovedEmailRepository, users database.UserRepository, audit AuditWriter, identity RecentIdentity, limit ApplyLimit) *ApplicantService {
	return &ApplicantService{applicants: applicants, preapproved: preapproved, users: users, audit: audit, identity: identity, limit: limit}
}

// ApproveApplicant 批准，给 role 级；seen 是动手的人看到他在哪一步（没通过的也能改成批准）。他下一次登录就进来
func (s *ApplicantService) ApproveApplicant(ctx context.Context, by model.Operator, userID int64, seen model.ApplicantState, role int) error {
	if err := s.mayGive(by, role); err != nil {
		return err
	}
	from := database.UserStatusWaiting
	if seen == model.ApplicantRejected {
		from = database.UserStatusRejected
	}
	return s.applicants.Approve(ctx, userID, from, role)
}

// RejectApplicant 拒绝一个在等的：他之后再来，说申请没有通过
func (s *ApplicantService) RejectApplicant(ctx context.Context, userID int64) error {
	return s.applicants.Reject(ctx, userID)
}

// DeleteApplicant 删掉一个没通过的，连同外部身份：他再来是一次新的申请
func (s *ApplicantService) DeleteApplicant(ctx context.Context, userID int64) error {
	return s.applicants.DeleteRejected(ctx, userID)
}

// PreapproveEmail 把一个邮箱加进预先批准的名单。对已经是成员、没有通过的人不起作用，不加（*model.PreapprovalRefused）；
// 配置不许他来申请的照加，在结果里说（名单不越过配置）
func (s *ApplicantService) PreapproveEmail(ctx context.Context, by model.Operator, email string, role int) (*model.PreapprovalAdded, error) {
	email = database.NormalizeEmail(email)
	if parsed, err := mail.ParseAddress(email); err != nil || parsed.Address != email {
		return nil, model.NewInputProblem(ErrBadPreapproval, "email", "format", nil, "邮箱格式不对")
	}
	if err := s.mayGive(by, role); err != nil {
		return nil, err
	}
	added, err := s.effectOf(ctx, email)
	if err != nil {
		return nil, err
	}
	operator, err := s.users.GetByID(ctx, by.UserID)
	if err != nil {
		return nil, fmt.Errorf("读账号: %w", err)
	}
	if operator == nil {
		return nil, database.ErrUserNotFound
	}
	err = s.preapproved.Add(ctx, &database.PreapprovedEmail{Email: email, Role: role, AddedByID: by.UserID, AddedBy: operator.Label()})
	if errors.Is(err, database.ErrEmailPreapproved) {
		return nil, &model.PreapprovalRefused{Reason: model.PreapprovalListed}
	}
	if err != nil {
		return nil, err
	}
	return added, nil
}

// RemovePreapproval 从名单里去掉一个邮箱；已经凭它进来的人不受影响
func (s *ApplicantService) RemovePreapproval(ctx context.Context, email string) error {
	_, err := s.preapproved.Remove(ctx, email)
	return err
}

// mayGive 能不能给这个等级：1–3；管理员要刚确认过是本人
func (s *ApplicantService) mayGive(by model.Operator, role int) error {
	if !model.ValidApplicantRole(role) {
		return model.NewInputProblem(ErrBadPreapproval, "role", "range", nil, "role 取 1–3")
	}
	if role == database.UserRoleAdmin {
		return s.identity.Require(by)
	}
	return nil
}

// effectOf 库里有没有用这个邮箱的人，加进名单对他意味着什么。邮箱只用来提醒：不拿它认人
func (s *ApplicantService) effectOf(ctx context.Context, email string) (*model.PreapprovalAdded, error) {
	members, err := s.users.ListPeople(ctx)
	if err != nil {
		return nil, fmt.Errorf("读成员: %w", err)
	}
	applicants, err := s.applicants.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读申请: %w", err)
	}
	added := &model.PreapprovalAdded{Effect: model.PreapprovalForNewcomer}
	for _, u := range members {
		if database.NormalizeEmail(u.Email) != email {
			continue
		}
		if u.Kind == database.UserKindSocial {
			return nil, &model.PreapprovalRefused{Reason: model.PreapprovalMember, Name: u.Label()}
		}
		added = &model.PreapprovalAdded{Effect: model.PreapprovalLocalMember, Name: u.Label()}
	}
	for _, a := range applicants {
		switch {
		case database.NormalizeEmail(a.Email) != email:
		case a.Status == database.UserStatusRejected && a.EmailVerified:
			return nil, &model.PreapprovalRefused{Reason: model.PreapprovalRejected, Name: a.Label()}
		case a.Status == database.UserStatusWaiting && a.EmailVerified:
			added = &model.PreapprovalAdded{Effect: model.PreapprovalForWaiting, Name: a.Label()}
		case a.Status == database.UserStatusWaiting && added.Effect == model.PreapprovalForNewcomer:
			added = &model.PreapprovalAdded{Effect: model.PreapprovalUnverified, Name: a.Label()}
		}
	}
	comesAsNew := added.Effect == model.PreapprovalForNewcomer || added.Effect == model.PreapprovalLocalMember
	added.OutsideAllowList = comesAsNew && !s.limit.Allows(email)
	return added, nil
}

// ExpireApplications 清掉在 before 之前申请、一直没有人处理的，各记一条审计；他再来是一次新的申请
func (s *ApplicantService) ExpireApplications(ctx context.Context, before time.Time) (int64, error) {
	expired, err := s.applicants.DeleteWaitingBefore(ctx, before)
	for _, a := range expired {
		entry := database.SystemAudit(database.AuditActionExpire, database.AuditResourceApplication, a.Label(), nil)
		if auditErr := s.audit.Create(context.WithoutCancel(ctx), entry); auditErr != nil {
			memberLog.ErrorContext(ctx, "清掉了过期的申请，审计没写成", "user_id", a.ID, "err", auditErr)
		}
	}
	return int64(len(expired)), err
}

// RecordPreapprovedEntry 有人凭预先批准的名单进来了：没有人在动手，由系统记一条批准，写明给了几级、是谁加的
func (s *ApplicantService) RecordPreapprovedEntry(ctx context.Context, user *database.User, used *database.PreapprovedEmail) {
	detail, err := json.Marshal(struct {
		Role          int    `json:"role"`
		PreapprovedBy string `json:"preapprovedBy"`
	}{used.Role, used.AddedBy})
	if err == nil {
		err = s.audit.Create(context.WithoutCancel(ctx), database.SystemAudit(database.AuditActionApprove, database.AuditResourceApplication, user.Label(), detail))
	}
	if err != nil {
		memberLog.ErrorContext(ctx, "预先批准的人进来了，审计没写成", "user_id", user.ID, "err", err)
	}
}
