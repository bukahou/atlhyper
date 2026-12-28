package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// ApplicantQuery 谁在等批准、预先批准了哪些邮箱（满足 service.QueryApplicants）
type ApplicantQuery struct {
	applicants  database.ApplicantRepository
	preapproved database.PreapprovedEmailRepository
}

// NewApplicantQuery 创建 ApplicantQuery
func NewApplicantQuery(applicants database.ApplicantRepository, preapproved database.PreapprovedEmailRepository) *ApplicantQuery {
	return &ApplicantQuery{applicants: applicants, preapproved: preapproved}
}

// GetAdmissions 成员页「待批准」与「预先批准的邮箱」两栏，侧栏的个数也从它来
func (q *ApplicantQuery) GetAdmissions(ctx context.Context) (*model.Admissions, error) {
	applicants, err := q.applicants.List(ctx)
	if err != nil {
		return nil, err
	}
	emails, err := q.preapproved.List(ctx)
	if err != nil {
		return nil, err
	}
	out := &model.Admissions{Waiting: []model.ApplicantView{}, Rejected: []model.ApplicantView{}, Preapproved: make([]model.PreapprovedView, 0, len(emails)),
		MaxWaiting: database.MaxWaitingApplicants, ExpiresInDays: model.ApplicationExpiresInDays, AssignableRoles: model.ApplicantRoles(), DefaultRole: model.DefaultApplicantRole}
	for _, a := range applicants {
		view := model.ApplicantView{ID: a.ID, Name: a.Label(), Email: a.Email, EmailVerified: a.EmailVerified, Upstream: a.Upstream,
			AppliedAt: a.CreatedAt.UTC().Format(time.RFC3339), LastAttemptAt: a.LastAttemptAt.UTC().Format(time.RFC3339)}
		if a.Status == database.UserStatusRejected {
			out.Rejected = append(out.Rejected, view)
		} else {
			out.Waiting = append(out.Waiting, view)
		}
	}
	for _, p := range emails {
		out.Preapproved = append(out.Preapproved, model.PreapprovedView{Email: p.Email, Role: p.Role, AddedBy: p.AddedBy, AddedAt: p.CreatedAt.UTC().Format(time.RFC3339)})
	}
	return out, nil
}
