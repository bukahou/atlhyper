package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/atlhyper_master_v2/service/query"
)

// memberRig 成员管理接真的 SQLite、服务层与身份内核（与 master.go 的装配一致）。库里有管理员 ops（动手的人）、
// 本地账号 viewer（1 级）、经 google 登录的 dana（1 级）与服务账号 chatbot
type memberRig struct {
	*UserHandler
	db       *database.DB
	accounts *localaccounts.LocalAccounts
	svc      service.Service

	ops, viewer, dana, chatbot int64
	// operator 动手的人；默认是 ops，刚确认过是本人
	operator middleware.Principal
}

func newMemberRig(t *testing.T) *memberRig {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	sessions := session.NewSessionManager(session.Config{Secret: "admin-test-secret-placeholder", AccessTTL: 15 * time.Minute, IdleTimeout: 7 * 24 * time.Hour, MaxLifetime: 30 * 24 * time.Hour}, db.AuthSessions)
	accounts := localaccountstest.New(t, db, sessions)
	q := query.NewQueryService(query.QueryServiceDeps{
		UserRepo: db.User, IdentityRepo: db.UserIdentity, Applicants: db.Applicants, Preapproved: db.Preapproved, LocalAccounts: accounts, ServiceAccountRepo: db.ServiceAccount, APITokenRepo: db.APIToken,
	})
	svc := service.NewService(q, nil, nil, nil, nil, operations.NewUserService(db.User, sessions, accounts, programaccesstest.Off(t, db), operations.NewRecentIdentity(sessions, "google")),
		operations.NewApplicantService(db.Applicants, db.Preapproved, db.User, db.Audit, operations.NewRecentIdentity(sessions, "google"), externallogin.AllowList{}), nil, nil,
		operations.NewServiceAccountService(db.ServiceAccount, db.APIToken, operations.NewRecentIdentity(sessions, "google")))
	r := &memberRig{UserHandler: NewUserHandler(svc, svc), db: db, accounts: accounts, svc: svc}

	ctx := context.Background()
	r.ops = r.local(t, "ops", middleware.RoleAdmin)
	localaccountstest.MarkPasswordSet(t, db, r.ops)
	r.viewer = r.local(t, "viewer", middleware.RoleViewer)
	dana := &database.SocialUser{InternalID: "k-dana", Status: 1, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: "Dana", Email: "dana@example.com"}}
	if err := db.SocialAccount.CreateWithIdentity(ctx, dana, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "sub-dana"}); err != nil {
		t.Fatal(err)
	}
	if r.dana = dana.ID; db.User.ChangeRole(ctx, dana.ID, middleware.RoleViewer) != nil {
		t.Fatal("改等级")
	}
	role := 1
	var err error
	if r.chatbot, err = svc.CreateServiceAccount(ctx, &model.CreateServiceAccountRequest{Name: "chatbot", Role: &role}); err != nil {
		t.Fatal(err)
	}
	r.operator = middleware.Principal{UserID: r.ops, Name: "ops", Level: middleware.RoleAdmin, Kind: database.UserKindLocal, SessionID: "s-ops", AuthenticatedAt: time.Now()}
	return r
}

// local 建一个还没设口令的本地账号
func (r *memberRig) local(t *testing.T, name string, role int) int64 {
	t.Helper()
	id, err := r.accounts.Create(context.Background(), 0, localaccounts.NewAccount{Username: name, Role: role})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (r *memberRig) request(method, body string) *http.Request {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	return req.WithContext(middleware.WithPrincipal(req.Context(), r.operator))
}

func (r *memberRig) post(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, r.request(http.MethodPost, body))
	return rec
}

func (r *memberRig) user(t *testing.T, id int64) *database.User {
	t.Helper()
	u, err := r.db.User.GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
