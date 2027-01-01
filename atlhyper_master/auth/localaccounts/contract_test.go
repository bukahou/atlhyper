package localaccounts

import (
	"context"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount/localaccounttest"
	"github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"

	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// openTestDB 真的 SQLite 文件，主控的连接参数与全部迁移
func openTestDB(t testing.TB) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

func seedLocal(db *database.DB) func(ctx context.Context, username, email string, verified bool) (account.UserID, error) {
	return func(ctx context.Context, username, email string, verified bool) (account.UserID, error) {
		u := &database.User{Username: username, Email: email, EmailVerified: verified, Status: database.UserStatusActive}
		err := db.LocalAccount.Create(ctx, u)
		return kernelID(u.ID), err
	}
}

// 内核给的契约：只看得见本地账号（第三方账号读不到、按用户名与邮箱找不到、列不出标识）
func TestContract_LocalView(t *testing.T) {
	localaccounttest.RunLocalView(t, func(t *testing.T) localaccounttest.LocalViewFixture {
		db := openTestDB(t)
		return localaccounttest.LocalViewFixture{Users: localUsers{db.LocalAccount}, Identifiers: localUsers{db.LocalAccount}, SeedLocal: seedLocal(db),
			SeedThirdParty: func(ctx context.Context, username, email string, verified bool) (account.UserID, error) {
				// 名单上的邮箱人与人之间不重复，相同的只能是上游给的那一个；以前建的第三方账号有账号名
				id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: username, Email: username + "@list.example", UpstreamEmail: email})
				_, err := db.Conn.ExecContext(ctx, `UPDATE users SET username = ?, upstream_email_verified = ? WHERE id = ?`, username, verified, id)
				return kernelID(id), err
			}}
	})
}

func TestContract_IdentifierStore(t *testing.T) {
	localaccounttest.RunIdentifierStore(t, func(t *testing.T) localaccounttest.IdentifierFixture {
		db := openTestDB(t)
		return localaccounttest.IdentifierFixture{Store: localUsers{db.LocalAccount}, Seed: seedLocal(db)}
	})
}

func TestContract_PasswordStore(t *testing.T) {
	localaccounttest.RunPasswordStore(t, func(t *testing.T) localaccounttest.PasswordFixture {
		db := openTestDB(t)
		store, err := sqlstore.NewStore(db.Conn, sqlstore.SQLite)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		return localaccounttest.PasswordFixture{Store: watchedPasswords{store, membership.NewMembership(db.Members), db.Conn}, Seed: func(ctx context.Context) (account.UserID, error) {
			n++
			return seedLocal(db)(ctx, "user-"+string(rune('a'+n)), "", false)
		}}
	})
}

// rig 装配好的本地账号，时钟可拨
type rig struct {
	*LocalAccounts
	t        *testing.T
	db       *database.DB
	sessions *session.Manager
	at       time.Time
	replaced []int64 // CredentialsReplaced 收到的
	// onReplaced 收到时做什么；nil = 什么都不做、说成功
	onReplaced func(id int64) error
}

func newRig(t *testing.T, change ...func(*Config)) *rig {
	t.Helper()
	r := &rig{t: t, db: openTestDB(t), at: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	now := func() time.Time { return r.at }
	r.sessions = session.NewSessionManager(session.Config{Secret: "local-accounts-test-secret-placeholder", AccessTTL: 15 * time.Minute,
		IdleTimeout: 7 * 24 * time.Hour, MaxLifetime: 30 * 24 * time.Hour, Now: now}, r.db.AuthSessions)
	cfg := Config{DB: r.db.Conn, Dialect: r.db.Engine.KernelDialects().LocalAccounts, Users: r.db.LocalAccount, Sessions: r.sessions, Roster: membership.NewMembership(r.db.Members), RootKey: "local-accounts-test-root-key-placeholder", SourceKnown: true,
		PublicURL: "https://atlhyper.example.com", Now: now, CredentialsReplaced: func(_ context.Context, id int64) error {
			r.replaced = append(r.replaced, id)
			if r.onReplaced != nil {
				return r.onReplaced(id)
			}
			return nil
		}}
	for _, c := range change {
		c(&cfg)
	}
	accounts, err := NewLocalAccounts(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.LocalAccounts = accounts
	return r
}

// member 建一个设好口令的账号
func (r *rig) member(name, password string) int64 {
	r.t.Helper()
	id := r.named(name)
	r.setPassword(id, password)
	return id
}

// named 一个有账号名、还没有口令的
func (r *rig) named(name string) int64 {
	r.t.Helper()
	u := &database.User{Username: name, Role: 1, Status: database.UserStatusActive}
	if err := r.db.LocalAccount.Create(context.Background(), u); err != nil {
		r.t.Fatal(err)
	}
	return u.ID
}

func (r *rig) setPassword(id int64, password string) *SignedIn {
	r.t.Helper()
	code, err := r.IssueSetupCode(context.Background(), 0, id, false)
	if err != nil {
		r.t.Fatal(err)
	}
	set, err := r.AcceptSetupCode(context.Background(), code.Username, code.Code, password, Client{})
	if err != nil || set.SignedIn == nil {
		r.t.Fatalf("设口令：%+v %v", set, err)
	}
	return set.SignedIn
}

func (r *rig) signIn(name, password string, client Client) *SignedIn {
	r.t.Helper()
	in, err := r.SignIn(context.Background(), name, password, client)
	if err != nil {
		r.t.Fatalf("登录 %s：%v", name, err)
	}
	return in
}

func (r *rig) alive(in *SignedIn) bool {
	_, err := r.sessions.VerifyAccessToken(context.Background(), in.Tokens.AccessToken)
	return err == nil
}
