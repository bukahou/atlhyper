package membership_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
)

type rig struct {
	*membership.Membership
	t  *testing.T
	db *database.DB
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := databasetest.Open(t) // 真的 SQLite，全部迁移
	repo.Init(db, db.Engine.Dialect())
	return &rig{membership.NewMembership(db.Members), t, db}
}

// register 用外部账号来占 email 那一行
func (r *rig) register(email, subject string) (int64, error) {
	user := &database.SocialUser{InternalID: "key-" + subject, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: subject, Email: email}}
	identity := &database.SocialIdentity{Issuer: "https://id.example.com", Subject: subject, Email: email}
	err := r.InTx(context.Background(), func(on database.Queryer) error {
		return r.RegisterExternal(context.Background(), on, email, user, identity)
	})
	return user.ID, err
}

func (r *rig) exec(statement string, args ...any) {
	r.t.Helper()
	if _, err := r.db.Conn.Exec(statement, args...); err != nil {
		r.t.Fatalf("%s：%v", statement, err)
	}
}

func (r *rig) count(query string, args ...any) (n int) {
	r.t.Helper()
	if err := r.db.Conn.QueryRow(query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *rig) user(id int64) *database.User {
	r.t.Helper()
	u, err := r.db.User.GetByID(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return u
}

func wantRefused(t *testing.T, what string, err error, reason membership.Reason, upstream string) {
	t.Helper()
	var refused *membership.Refused
	if !errors.As(err, &refused) || refused.Reason != reason || refused.Upstream != upstream {
		t.Errorf("%s：%v，应为 %s %s", what, err, reason, upstream)
	}
}

// 在名单里的占得住：成了用外部账号登录的、注册过、名单上的等级，编号就是名单那一行的；大小写与两头的空白不算不同
func TestRegisterExternal(t *testing.T) {
	r := newRig(t)
	id := membershiptest.Listed(t, r.db, " Alice@Example.com ", 2)
	if s, err := r.Find(t.Context(), r.db.Conn, "alice@EXAMPLE.com"); err != nil || s != (membership.Standing{UserID: id}) {
		t.Errorf("还没注册：%+v %v", s, err)
	}
	r.exec(`INSERT INTO idp_local_codes (purpose, subject, id, code_hash, expires_at) VALUES ('setup', CAST(? AS CHAR), 'c', x'00', 0)`, id)
	got, err := r.register("ALICE@example.com", "sub-alice")
	if err != nil || got != id {
		t.Fatalf("%d %v，应为 %d", got, err, id)
	}
	u := r.user(id)
	if u.Kind != database.UserKindSocial || u.Email != "alice@example.com" || u.Role != 2 || u.RegisteredAt == nil || u.Upstream != "google" || u.AddedBy != "ops" || !u.CanSignIn() {
		t.Errorf("%+v", u)
	}
	if owner, found, _ := r.db.UserIdentity.FindUserID(t.Context(), "https://id.example.com", "sub-alice"); !found || owner != id {
		t.Errorf("外部身份指向 %d %v", owner, found)
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "alice@example.com"); s != (membership.Standing{UserID: id, Registered: true, Method: membership.External, Upstream: "google"}) {
		t.Errorf("注册之后：%+v", s)
	}
}

// 占不到的各有各的说法，什么都不留
func TestRegisterExternal_Refused(t *testing.T) {
	r := newRig(t)
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob"})
	withPassword := &database.User{Username: "carol", Email: "Carol@example.com", Status: 1}
	if err := r.db.LocalAccount.Create(t.Context(), withPassword); err != nil {
		t.Fatal(err)
	}
	off, half := membershiptest.Listed(t, r.db, "off@example.com", 1), membershiptest.Listed(t, r.db, "half@example.com", 1)
	r.exec(`UPDATE users SET status = 0 WHERE id = ?`, off)
	r.exec(`INSERT INTO idp_local_passwords (user_id, password_hash) VALUES (CAST(? AS CHAR), 'h')`, half) // 口令存下了，注册时间还没记上
	r.exec(`INSERT INTO users (kind, username, password_hash, email, created_at, updated_at) VALUES ('service', 'bot', '!', 'bot@example.com', '', '')`)
	before := r.count(`SELECT COUNT(*) FROM users`)
	for email, want := range map[string][2]string{
		"nobody@example.com": {"not_listed"}, "": {"not_listed"}, "bot@example.com": {"not_listed"}, "off@example.com": {"disabled"},
		"bob@example.com": {"registered_with_external", "google"}, "carol@example.com": {"registered_with_password"}, "half@example.com": {"registered_with_password"},
	} {
		_, err := r.register(email, "sub-mallory")
		wantRefused(t, email, err, membership.Reason(want[0]), want[1])
	}
	if n := r.count(`SELECT COUNT(*) FROM users`); n != before || r.count(`SELECT COUNT(*) FROM user_identities WHERE subject = 'sub-mallory'`) != 0 {
		t.Errorf("占不到却留下了东西：%d 行", n)
	}
}

// 身份、稳定键已经属于别人：整个退回，那一行还留在名单里等着
func TestRegisterExternal_Conflicts(t *testing.T) {
	r := newRig(t)
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob"})
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	if _, err := r.register("alice@example.com", "bob"); !errors.Is(err, database.ErrInternalIDTaken) {
		t.Errorf("同一个稳定键：%v", err)
	}
	r.exec(`UPDATE users SET internal_id = 'another' WHERE internal_id = 'key-bob'`)
	if _, err := r.register("alice@example.com", "bob"); !errors.Is(err, database.ErrIdentityExists) {
		t.Errorf("同一个身份：%v", err)
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "alice@example.com"); s.Registered || s.Method != "" {
		t.Errorf("没占成，那一行却变了：%+v", s)
	}
}

// 几个人一起抢同一行：只成一个，别的都说已经注册过
func TestRegisterExternal_OnlyOneWins(t *testing.T) {
	r := newRig(t)
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	const callers = 8
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range callers {
		wg.Go(func() {
			<-start
			_, errs[i] = r.register("alice@example.com", fmt.Sprintf("sub-%d", i))
		})
	}
	close(start)
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		wantRefused(t, "没抢到的", err, membership.RegisteredWithExternal, "google")
	}
	if won != 1 || r.count(`SELECT COUNT(*) FROM user_identities`) != 1 {
		t.Errorf("成了 %d 个，留下 %d 个外部身份", won, r.count(`SELECT COUNT(*) FROM user_identities`))
	}
}

// 设了第一个口令算注册过，早就注册过的时间不变；这一行已经给外部账号占走了要说出来
func TestRegisterLocal(t *testing.T) {
	r := newRig(t)
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	if err := r.RegisterLocal(t.Context(), r.db.Conn, id, "Alice@example.com"); err != nil || r.user(id).RegisteredAt == nil {
		t.Fatalf("%v %+v", err, r.user(id))
	}
	r.exec(`UPDATE users SET registered_at = '2026-01-02T00:00:00Z' WHERE id = ?`, id)
	if err := r.RegisterLocal(t.Context(), r.db.Conn, id, "alice@example.com"); err != nil || r.user(id).RegisteredAt.Year() != 2026 || r.user(id).RegisteredAt.Month() != 1 {
		t.Errorf("再设一次口令，注册时间变了：%v %+v", err, r.user(id))
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "alice@example.com"); s.Method != membership.Password || !s.Registered {
		t.Errorf("%+v", s)
	}
	bob := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob"})
	wantRefused(t, "外部账号占走了", r.RegisterLocal(t.Context(), r.db.Conn, bob, "bob@example.com"), membership.RegisteredWithExternal, "google")

	// 核对完码、口令写进去之前，管理员换了他的邮箱，或停用了他
	carol := membershiptest.Listed(t, r.db, "carol@example.com", 1)
	r.exec(`UPDATE users SET email = 'carol@new.example' WHERE id = ?`, carol)
	wantRefused(t, "换了邮箱", r.RegisterLocal(t.Context(), r.db.Conn, carol, "carol@example.com"), membership.NotListed, "")
	r.exec(`UPDATE users SET status = 0 WHERE id = ?`, carol)
	wantRefused(t, "停用了", r.RegisterLocal(t.Context(), r.db.Conn, carol, "carol@new.example"), membership.Disabled, "")
	if r.user(carol).RegisteredAt != nil {
		t.Error("没占到就不该记成注册过")
	}
}

// 用外部账号登录的改成用口令登录：外部身份没了、网页登录全退，编号、名字、邮箱、等级、注册时间都在；还没有口令时别人占不走这一行
func TestSwitchToPassword(t *testing.T) {
	r := newRig(t)
	id := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob", Name: "Bob", Role: 3})
	before := r.user(id)
	switchTo := func(id int64) error {
		return r.InTx(t.Context(), func(on database.Queryer) error { return r.SwitchToPassword(t.Context(), on, id) })
	}
	if err := switchTo(id); err != nil {
		t.Fatal(err)
	}
	after := r.user(id)
	if after.Kind != database.UserKindLocal || after.Email != before.Email || after.DisplayName != before.DisplayName || after.Role != 3 || after.Status != before.Status ||
		after.RegisteredAt == nil || after.Upstream != "" || r.count(`SELECT COUNT(*) FROM user_identities`) != 0 {
		t.Errorf("之前 %+v\n之后 %+v", before, after)
	}
	if err := switchTo(id); !errors.Is(err, database.ErrUserNotFound) {
		t.Errorf("已经是本地账号：%v", err)
	}
	err := r.InTx(t.Context(), func(on database.Queryer) error {
		return r.RegisterExternal(t.Context(), on, "bob@example.com", &database.SocialUser{InternalID: "again", Upstream: "google"}, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "bob"})
	})
	wantRefused(t, "那个外部账号再来", err, membership.RegisteredWithPassword, "")
}

func (r *rig) rejoin(id int64, email string) (*membership.Rejoined, error) {
	var out *membership.Rejoined
	err := r.InTx(context.Background(), func(on database.Queryer) (err error) {
		out, err = r.Rejoin(context.Background(), on, id, email)
		return err
	})
	return out, err
}

// 新邮箱加进了名单：并回原来的账号，编号、外部身份不变，邮箱与等级按新的那一行，新的那一行连同没用掉的码没了
func TestRejoin(t *testing.T) {
	r := newRig(t)
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "ops", Role: 3})
	id := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "alice", Role: 3})
	next := membershiptest.Listed(t, r.db, "alice@new.example", 1)
	r.exec(`INSERT INTO idp_local_codes (purpose, subject, id, code_hash, expires_at) VALUES ('setup', CAST(? AS CHAR), 'c', x'00', 0)`, next)
	r.exec(`UPDATE users SET added_by = 'carol', added_by_id = 9 WHERE id = ?`, next)
	joined, err := r.rejoin(id, "Alice@New.example")
	if err != nil || joined == nil || *joined != (membership.Rejoined{Role: 1, AddedBy: "carol"}) {
		t.Fatalf("%+v %v", joined, err)
	}
	if u := r.user(id); u.Email != "alice@new.example" || u.Role != 1 || u.Kind != database.UserKindSocial || u.RegisteredAt == nil || u.AddedBy != "carol" || u.AddedByID != 9 {
		t.Errorf("%+v", u)
	}
	if r.user(next) != nil || r.count(`SELECT COUNT(*) FROM idp_local_codes`) != 0 || r.count(`SELECT COUNT(*) FROM user_identities WHERE user_id = ?`, id) != 1 {
		t.Error("新的那一行与它的码要没掉，外部身份要留着")
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "alice@example.com"); s.UserID != 0 {
		t.Errorf("旧邮箱还在名单里：%+v", s)
	}
}

// 名单里没有、已经有人用、停用着的都并不过来，什么都不动；账号没了的整个退回，那一行还在
func TestRejoin_NothingToJoin(t *testing.T) {
	r := newRig(t)
	id := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "alice", Role: 2})
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob"})
	off := membershiptest.Listed(t, r.db, "off@example.com", 1)
	r.exec(`UPDATE users SET status = 0 WHERE id = ?`, off)
	for _, email := range []string{"nobody@example.com", "bob@example.com", "off@example.com", ""} {
		if joined, err := r.rejoin(id, email); joined != nil || err != nil {
			t.Errorf("%q：%+v %v", email, joined, err)
		}
	}
	if u := r.user(id); u.Email != "alice@example.com" || u.Role != 2 || r.count(`SELECT COUNT(*) FROM users`) != 3 {
		t.Errorf("%+v", u)
	}
	membershiptest.Listed(t, r.db, "new@example.com", 1)
	if joined, err := r.rejoin(404, "new@example.com"); joined != nil || !errors.Is(err, database.ErrUserNotFound) {
		t.Errorf("账号没了：%+v %v", joined, err)
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "new@example.com"); s.UserID == 0 {
		t.Error("没并成，名单里的那一行却没了")
	}
}

// 只剩他一个进得来的管理员：等级不往下改，不然没有人进得来管理
func TestRejoin_KeepsTheLastAdmin(t *testing.T) {
	r := newRig(t)
	id := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "ops", Role: 3})
	membershiptest.Listed(t, r.db, "waiting-admin@example.com", 3) // 还没注册的管理员不算进得来
	membershiptest.Listed(t, r.db, "ops@new.example", 1)
	if joined, err := r.rejoin(id, "ops@new.example"); err != nil || joined == nil || joined.Role != 3 || r.user(id).Role != 3 {
		t.Errorf("%+v %v", joined, err)
	}
}

// 换邮箱：登录方式、码、网页登录一起没，回到还没注册；编号、账号名、等级、启停都在，之后凭新邮箱再占住同一行
func TestResetSignIn(t *testing.T) {
	r := newRig(t)
	id := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "alice", Name: "Alice", Role: 2})
	r.exec(`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s', ?, 'oidc', '', '', '', '')`, id)
	local := &database.User{Username: "bob", Email: "bob@example.com", Role: 1, Status: 0}
	if err := r.db.LocalAccount.Create(t.Context(), local); err != nil {
		t.Fatal(err)
	}
	r.exec(`INSERT INTO idp_local_passwords (user_id, password_hash) VALUES (CAST(? AS CHAR), 'h')`, local.ID)
	r.exec(`INSERT INTO idp_local_codes (purpose, subject, id, code_hash, expires_at) VALUES ('recovery', CAST(? AS CHAR), 'c', x'00', 0)`, local.ID)
	for id, email := range map[int64]string{id: "Alice@New.example", local.ID: "bob@example.com"} {
		if err := r.InTx(t.Context(), func(on database.Queryer) error { return r.ResetSignIn(t.Context(), on, id, email) }); err != nil {
			t.Fatal(err)
		}
		if u := r.user(id); u.Kind != database.UserKindLocal || u.RegisteredAt != nil || u.Email != strings.ToLower(email) || u.Upstream != "" || u.EmailVerified {
			t.Errorf("%+v", u)
		}
	}
	if u := r.user(id); u.Role != 2 || u.Status != 1 || u.DisplayName != "Alice" {
		t.Errorf("等级、启停、名字要在：%+v", u)
	}
	if u := r.user(local.ID); u.Username != "bob" || u.Status != 0 {
		t.Errorf("停用着的照旧停用：%+v", u)
	}
	if n := r.count(`SELECT (SELECT COUNT(*) FROM user_identities) + (SELECT COUNT(*) FROM idp_local_passwords) + (SELECT COUNT(*) FROM idp_local_codes) + (SELECT COUNT(*) FROM auth_sessions WHERE revoked_at IS NULL)`); n != 0 {
		t.Errorf("还留着 %d 样", n)
	}
	if again, err := r.register("alice@new.example", "alice"); err != nil || again != id {
		t.Errorf("用同一个外部账号重新注册：%d %v", again, err)
	}
}

// 换不了的什么都不动：是管理员、名单里已经有别人用、不是人、没有这个人
func TestResetSignIn_Refused(t *testing.T) {
	r := newRig(t)
	ops := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "ops", Role: 3})
	alice := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "alice", Role: 1})
	r.exec(`INSERT INTO users (id, kind, username, password_hash, role, created_at, updated_at) VALUES (50, 'service', 'bot', '!', 1, '', '')`)
	for what, c := range map[string]struct {
		id    int64
		email string
		want  error
	}{
		"管理员": {ops, "new@example.com", database.ErrMemberIsAdmin}, "别人在用": {alice, "OPS@example.com", database.ErrEmailTaken},
		"服务账号": {50, "new@example.com", database.ErrUserNotFound}, "没有这个人": {404, "new@example.com", database.ErrUserNotFound},
	} {
		if err := r.InTx(t.Context(), func(on database.Queryer) error { return r.ResetSignIn(t.Context(), on, c.id, c.email) }); !errors.Is(err, c.want) {
			t.Errorf("%s：%v，应为 %v", what, err, c.want)
		}
	}
	if r.count(`SELECT COUNT(*) FROM user_identities`) != 2 || r.user(alice).RegisteredAt == nil || r.user(ops).RegisteredAt == nil {
		t.Error("没换成却动了他们的登录方式")
	}
}

// 加：已经在名单里的说出来、不动它；一起加的要么都成要么都不成
func TestAdd(t *testing.T) {
	r := newRig(t)
	bob := membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob", Role: 2})
	add := func(members ...database.NewMember) (added []bool, err error) {
		err = r.InTx(t.Context(), func(on database.Queryer) error { added, err = r.Add(t.Context(), on, members); return err })
		return added, err
	}
	added, err := add(database.NewMember{Email: "Alice@example.com", Role: 1, AddedByID: 7, AddedBy: "ops"}, database.NewMember{Email: "bob@example.com", Role: 3}, database.NewMember{Email: "alice@example.com", Role: 3})
	if err != nil || fmt.Sprint(added) != "[true false false]" || r.user(bob).Role != 2 {
		t.Errorf("%v %v", added, err)
	}
	u, _ := r.db.Members.FindByEmail(t.Context(), r.db.Conn, "alice@example.com")
	if u == nil || u.Role != 1 || u.RegisteredAt != nil || u.AddedBy != "ops" || u.AddedByID != 7 || u.CanSignIn() {
		t.Errorf("%+v", u)
	}
	r.exec(`CREATE TABLE stuck_on (email VARCHAR(320), CHECK (email <> 'dana@example.com'))`)
	r.exec(`CREATE TRIGGER stuck BEFORE INSERT ON users FOR EACH ROW BEGIN INSERT INTO stuck_on (email) VALUES (NEW.email); END`)
	if _, err := add(database.NewMember{Email: "carol@example.com", Role: 1}, database.NewMember{Email: "dana@example.com", Role: 1}); err == nil {
		t.Error("有一个写不进去，应当报错")
	}
	if s, _ := r.Find(t.Context(), r.db.Conn, "carol@example.com"); s.UserID != 0 {
		t.Error("报了错却加进去了一个")
	}
}
