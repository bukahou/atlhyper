package incidentflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

func setup(t *testing.T) (*Service, *database.DB) {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for _, inc := range []*database.AIOpsIncident{
		{ID: "inc-live", ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at},
		{ID: "inc-done", ClusterID: "c1", State: "stable", Severity: "low", Subject: "shop/deployment/web", StartedAt: at, CreatedAt: at},
	} {
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []*database.User{
		{Username: "alice", DisplayName: "Alice", Role: 2, Status: 1, Kind: database.UserKindLocal},
		{Username: "bob", Role: 2, Status: 1, Kind: database.UserKindLocal},
		{Username: "viewer", Role: 1, Status: 1, Kind: database.UserKindLocal},
		{Username: "gone", Role: 3, Status: 0, Kind: database.UserKindLocal},
	} {
		if err := db.LocalAccount.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	s := NewIncidentFlow(db.IncidentOwners, db.AIOpsIncident, db.User, func(role int) bool { return role >= 2 })
	s.now = func() time.Time { return at.Add(time.Minute) }
	return s, db
}

func userID(t *testing.T, db *database.DB, name string) int64 {
	t.Helper()
	u, err := db.User.GetByUsername(context.Background(), name)
	if err != nil || u == nil {
		t.Fatalf("用户 %s：%v", name, err)
	}
	return u.ID
}

func TestFlow(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice, bob, viewer, gone := userID(t, db, "alice"), userID(t, db, "bob"), userID(t, db, "viewer"), userID(t, db, "gone")
	var published []aiops.IncidentActivity
	s.SubscribeActivity(func(a aiops.IncidentActivity) { published = append(published, a) })

	if _, err := s.Claim(ctx, "inc-done", alice, seenNow(t, db, "inc-done")); !errors.Is(err, ErrNotActive) {
		t.Errorf("已恢复的不能认领：%v", err)
	}
	if err := s.Release(ctx, "inc-done", alice, seenNow(t, db, "inc-done")); !errors.Is(err, ErrNotActive) {
		t.Errorf("已恢复的不能放手（关闭后处理人保留）：%v", err)
	}
	if _, err := s.Claim(ctx, "nope", alice, seenNow(t, db, "nope")); !errors.Is(err, model.ErrIncidentNotFound) {
		t.Errorf("没有的事件：%v", err)
	}
	o, err := s.Claim(ctx, "inc-live", alice, seenNow(t, db, "inc-live"))
	if err != nil || o.Name != "Alice" {
		t.Fatalf("认领：%+v %v", o, err)
	}
	for name, to := range map[string]int64{"只读的人": viewer, "已停用": gone} {
		if _, err := s.Handoff(ctx, "inc-live", alice, to, "", seenNow(t, db, "inc-live")); !errors.Is(err, ErrTargetNotAllowed) {
			t.Errorf("转交给%s：%v", name, err)
		}
	}
	if o, err = s.Handoff(ctx, "inc-live", alice, bob, "我去开会", seenNow(t, db, "inc-live")); err != nil || o.Name != "bob" {
		t.Fatalf("转交：%+v %v", o, err)
	}
	if err := s.Release(ctx, "inc-live", bob, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, "inc-live", bob, seenNow(t, db, "inc-live")); !errors.Is(err, ErrNoOwner) {
		t.Errorf("没人认领时放手：%v", err)
	}

	// 时间线：三条，结构化读回
	rows, _ := db.AIOpsIncident.GetTimeline(ctx, "inc-live")
	tl := []*aiops.IncidentTimeline{}
	for _, r := range rows {
		tl = append(tl, &aiops.IncidentTimeline{Timestamp: r.Timestamp, EventType: r.EventType, Detail: r.Detail})
	}
	items := incident.BuildTimelineView(tl)
	if len(items) != 3 || items[0].Kind != aiops.TimelineItemClaimed || items[0].Actor != "Alice" ||
		items[1].Kind != aiops.TimelineItemHandedOff || items[1].Target != "bob" || items[1].Note != "我去开会" || items[2].Kind != aiops.TimelineItemReleased {
		t.Errorf("时间线：%+v", items)
	}

	// 成功的三步各通知一次（失败的不通知），内容是结构化的
	if len(published) != 3 ||
		published[0].Kind != aiops.ActivityClaimed || published[0].Actor != "Alice" || published[0].IncidentID != "inc-live" ||
		published[1].Kind != aiops.ActivityHandedOff || published[1].Actor != "Alice" || published[1].To != "bob" || published[1].Note != "我去开会" ||
		published[2].Kind != aiops.ActivityReleased || published[2].Actor != "bob" {
		t.Errorf("通知监听者：%+v", published)
	}

	list, err := s.Assignable(ctx, 0)
	if err != nil || len(list) != 2 {
		t.Errorf("能接手的人（有权限且在用）：%+v %v", list, err)
	}
	// 转交的人选里没有自己
	list, err = s.Assignable(ctx, alice)
	if err != nil || len(list) != 1 || list[0].ID == alice {
		t.Errorf("不含自己：%+v %v", list, err)
	}
}

// 操作的人在库里查不到（账号刚被删）：错误里写清是哪个用户、不存在，不带空的原因
func TestFlow_UnknownActorNamed(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	const missing = 999
	seen := seenNow(t, db, "inc-live")
	_, claimErr := s.Claim(ctx, "inc-live", missing, seen)
	_, handoffErr := s.Handoff(ctx, "inc-live", missing, userID(t, db, "bob"), "", seen)
	for step, err := range map[string]error{"认领": claimErr, "转交": handoffErr, "放手": s.Release(ctx, "inc-live", missing, seen)} {
		if err == nil || err.Error() != "用户 999 不存在" {
			t.Errorf("%s：%v", step, err)
		}
	}
}

// 第三方账号的名字是本人在上游填的：处理人、时间线、可转交的人里都带上游名，和同名的本地账号分得开
func TestFlow_SocialAccountNames(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	social := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "a", Name: "Alice", Role: 2})

	people, err := s.Assignable(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range people {
		names = append(names, p.Name)
	}
	if want := []string{"Alice", "bob", "Alice (google)"}; !slices.Equal(names, want) {
		t.Errorf("可转交的人 %v，want %v", names, want)
	}
	var published []aiops.IncidentActivity
	s.SubscribeActivity(func(a aiops.IncidentActivity) { published = append(published, a) })
	owner, err := s.Claim(ctx, "inc-live", social, seenNow(t, db, "inc-live"))
	if err != nil || owner.Name != "Alice (google)" || len(published) != 1 || published[0].Actor != "Alice (google)" {
		t.Errorf("认领：%+v %v，发出 %+v", owner, err, published)
	}
}

// 没有名字的人：可转交的人里写邮箱（页面直接用它）；记进处理人、时间线的，与发出去的通知里只写编号（之后会给到模型）；那边给的名字一样的，后面写上邮箱
func TestFlow_NamelessAndNamesakes(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	nameless := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "lin", Role: 2})
	membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "kim", Name: "Kim", Role: 2})
	membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "kim.y", Name: "Kim", Role: 2})
	people, err := s.Assignable(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range people {
		names = append(names, p.Name)
	}
	if want := []string{"Alice", "bob", "lin@example.com (google)", "Kim (google) · kim@example.com", "Kim (google) · kim.y@example.com"}; !slices.Equal(names, want) {
		t.Errorf("可转交的人 %v，应为 %v", names, want)
	}
	var published []aiops.IncidentActivity
	s.SubscribeActivity(func(a aiops.IncidentActivity) { published = append(published, a) })
	outside := fmt.Sprintf("#%d (google)", nameless)
	owner, err := s.Handoff(ctx, "inc-live", userID(t, db, "alice"), nameless, "", seenNow(t, db, "inc-live"))
	if err != nil || owner.Name != outside {
		t.Fatalf("%+v %v", owner, err)
	}
	if row, err := db.IncidentOwners.Get(ctx, "inc-live"); err != nil || row == nil || row.Name != outside {
		t.Errorf("记下的处理人该是 %s：%+v %v", outside, row, err)
	}
	if _, err := s.Claim(ctx, "inc-live", nameless, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, "inc-live", nameless, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if len(published) != 3 || published[0].To != outside || published[1].Actor != outside || published[2].Actor != outside {
		t.Errorf("发到外面的：%+v", published)
	}
	rows, _ := db.AIOpsIncident.GetTimeline(ctx, "inc-live")
	if len(rows) != 3 {
		t.Fatalf("时间线 %d 条", len(rows))
	}
	for _, row := range rows {
		if strings.Contains(row.Detail, "example.com") || !strings.Contains(row.Detail, outside) {
			t.Errorf("时间线该记 %s：%s", outside, row.Detail)
		}
	}
}
