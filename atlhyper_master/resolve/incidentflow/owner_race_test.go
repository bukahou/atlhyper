package incidentflow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// hookUsers 第一次读用户时先跑 before：请求读完事件与处理人、还没写的那一刻，让另一个操作先提交
type hookUsers struct {
	database.UserRepository
	once   sync.Once
	before func()
}

func (h *hookUsers) GetByID(ctx context.Context, id int64) (*database.User, error) {
	h.once.Do(func() {
		if h.before != nil {
			h.before()
		}
	})
	return h.UserRepository.GetByID(ctx, id)
}

// raceRig 两个服务视图操作同一个库：first 是被插队的那次请求（只数它发出的活动），other 是插队的操作
type raceRig struct {
	first, other *Service
	db           *database.DB
	hook         *hookUsers
	activities   []aiops.IncidentActivity
	alice, bob   int64
	carol        int64
}

func newRaceRig(t *testing.T) *raceRig {
	t.Helper()
	first, db := setup(t)
	carol := &database.User{Username: "carol", Role: 2, Status: 1, Kind: database.UserKindLocal}
	if err := db.LocalAccount.Create(context.Background(), carol); err != nil {
		t.Fatal(err)
	}
	other := NewIncidentFlow(db.IncidentOwners, db.AIOpsIncident, db.User, first.canManage)
	other.now = first.now
	r := &raceRig{first: first, other: other, db: db, alice: userID(t, db, "alice"), bob: userID(t, db, "bob"), carol: carol.ID}
	r.hook = &hookUsers{UserRepository: db.User}
	first.users = r.hook
	first.SubscribeActivity(func(a aiops.IncidentActivity) { r.activities = append(r.activities, a) })
	return r
}

// seen 页面上看到的处理人版本
func (r *raceRig) seen(t *testing.T) int64 {
	t.Helper()
	v, err := r.db.IncidentOwners.Ownerships(context.Background(), []string{"inc-live"})
	if err != nil {
		t.Fatal(err)
	}
	return v["inc-live"].Version
}

// 认领 / 转交 / 放手的请求读完库、还没写时，另一个操作先提交了：请求按冲突失败，库里留的是先提交的那个，
// 不多一条时间线、不发活动
func TestFlow_StaleOwnerRequestsRejected(t *testing.T) {
	ctx := context.Background()
	closeIncident := func(r *raceRig) func() {
		return func() {
			if err := r.db.AIOpsIncident.Resolve(ctx, "inc-live", time.Date(2026, 12, 1, 5, 1, 0, 0, time.UTC), "recovered"); err != nil {
				t.Fatal(err)
			}
		}
	}
	bobClaims := func(r *raceRig) func() {
		return func() {
			if _, err := r.other.Claim(ctx, "inc-live", r.bob, r.seen(t)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name string
		// aliceOwns 请求之前 alice 已认领
		aliceOwns bool
		interfere func(r *raceRig) func()
		call      func(r *raceRig, seen int64) error
		// wantOwner 之后库里的处理人（0 = 没人）
		wantOwner func(r *raceRig) int64
		wantErr   error
	}{
		{"已结案_认领", false, closeIncident, func(r *raceRig, v int64) error { _, err := r.first.Claim(ctx, "inc-live", r.alice, v); return err },
			func(*raceRig) int64 { return 0 }, ErrNotActive},
		{"已结案_转交", true, closeIncident, func(r *raceRig, v int64) error {
			_, err := r.first.Handoff(ctx, "inc-live", r.alice, r.bob, "", v)
			return err
		},
			func(r *raceRig) int64 { return r.alice }, ErrNotActive},
		{"已结案_放手", true, closeIncident, func(r *raceRig, v int64) error { return r.first.Release(ctx, "inc-live", r.alice, v) },
			func(r *raceRig) int64 { return r.alice }, ErrNotActive},
		{"处理人已变_认领", false, bobClaims, func(r *raceRig, v int64) error { _, err := r.first.Claim(ctx, "inc-live", r.alice, v); return err },
			func(r *raceRig) int64 { return r.bob }, ErrOwnerChanged},
		{"处理人已变_转交", true, bobClaims, func(r *raceRig, v int64) error {
			_, err := r.first.Handoff(ctx, "inc-live", r.alice, r.carol, "", v)
			return err
		},
			func(r *raceRig) int64 { return r.bob }, ErrOwnerChanged},
		{"处理人已变_放手", true, bobClaims, func(r *raceRig, v int64) error { return r.first.Release(ctx, "inc-live", r.alice, v) },
			func(r *raceRig) int64 { return r.bob }, ErrOwnerChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRaceRig(t)
			if tc.aliceOwns {
				if _, err := r.other.Claim(ctx, "inc-live", r.alice, 0); err != nil {
					t.Fatal(err)
				}
			}
			seen := r.seen(t)
			r.hook.before = tc.interfere(r)
			before := timelineCount(t, r.db, "inc-live")
			err := tc.call(r, seen)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("应按 %v 失败：%v", tc.wantErr, err)
			}
			got := ownerOf(t, r.db, "inc-live")
			want := tc.wantOwner(r)
			if (want == 0) != (got == nil) || (got != nil && got.UserID != want) {
				t.Errorf("处理人应是 %d：%+v", want, got)
			}
			if after := timelineCount(t, r.db, "inc-live"); after != before+interferedTimeline(tc.name) {
				t.Errorf("时间线只多插队的那一条：%d → %d", before, after)
			}
			if len(r.activities) != 0 {
				t.Errorf("失败的请求不发活动：%+v", r.activities)
			}
		})
	}
}

// interferedTimeline 插队的操作自己记的时间线条数（结案不记，认领记一条）
func interferedTimeline(name string) int {
	if len(name) >= len("处理人已变") && name[:len("处理人已变")] == "处理人已变" {
		return 1
	}
	return 0
}

// 时间线的插入被库静默忽略（影响 0 行、不报错）：三种操作都按失败回滚，处理人不变、不发活动
func TestFlow_TimelineIgnoredRollsBack(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		aliceOwns bool
		call      func(r *raceRig, seen int64) error
	}{
		{"认领", false, func(r *raceRig, v int64) error { _, err := r.first.Claim(ctx, "inc-live", r.alice, v); return err }},
		{"转交", true, func(r *raceRig, v int64) error {
			_, err := r.first.Handoff(ctx, "inc-live", r.alice, r.bob, "", v)
			return err
		}},
		{"放手", true, func(r *raceRig, v int64) error { return r.first.Release(ctx, "inc-live", r.alice, v) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRaceRig(t)
			if tc.aliceOwns {
				if _, err := r.other.Claim(ctx, "inc-live", r.alice, 0); err != nil {
					t.Fatal(err)
				}
			}
			seen := r.seen(t)
			before := ownerOf(t, r.db, "inc-live")
			if _, err := r.db.Conn.ExecContext(ctx, `CREATE TRIGGER ignore_timeline BEFORE INSERT ON aiops_incident_timeline BEGIN SELECT RAISE(IGNORE); END`); err != nil {
				t.Fatal(err)
			}
			if err := tc.call(r, seen); err == nil {
				t.Fatal("时间线没写上时应失败")
			}
			after := ownerOf(t, r.db, "inc-live")
			if (before == nil) != (after == nil) || (before != nil && (before.UserID != after.UserID || before.Awaiting != after.Awaiting)) {
				t.Errorf("处理人不应改变：%+v → %+v", before, after)
			}
			if v := r.seen(t); v != seen {
				t.Errorf("处理人版本不应前进：%d → %d", seen, v)
			}
			if len(r.activities) != 0 {
				t.Errorf("失败的请求不发活动：%+v", r.activities)
			}
		})
	}
}

// 同一秒里转出又转回（alice → bob → alice）：别人页面上还停在最初那一刻的放手按冲突失败，不把转回来的 alice 清掉
func TestFlow_SameSecondHandBackRejectsStalePage(t *testing.T) {
	ctx := context.Background()
	r := newRaceRig(t)
	if _, err := r.other.Claim(ctx, "inc-live", r.alice, 0); err != nil {
		t.Fatal(err)
	}
	stale := r.seen(t) // carol 的页面停在这里
	if _, err := r.other.Handoff(ctx, "inc-live", r.alice, r.bob, "", r.seen(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.other.Handoff(ctx, "inc-live", r.bob, r.alice, "", r.seen(t)); err != nil {
		t.Fatal(err)
	}
	if err := r.first.Release(ctx, "inc-live", r.carol, stale); !errors.Is(err, ErrOwnerChanged) {
		t.Fatalf("停在转出之前的放手应按处理人已变失败：%v", err)
	}
	if o := ownerOf(t, r.db, "inc-live"); o == nil || o.UserID != r.alice {
		t.Errorf("处理人仍是转回来的 alice：%+v", o)
	}
	if len(r.activities) != 0 {
		t.Errorf("失败的请求不发活动：%+v", r.activities)
	}
	// 对照：带着最新版本放手照常
	if err := r.first.Release(ctx, "inc-live", r.carol, r.seen(t)); err != nil {
		t.Fatal(err)
	}
	if o := ownerOf(t, r.db, "inc-live"); o != nil {
		t.Errorf("放手后没人：%+v", o)
	}
}

// 放手也让版本前进：无人 → 有人 → 无人之后，停在最初「无人」那一刻的认领按冲突失败
func TestFlow_ReleaseAdvancesVersion(t *testing.T) {
	ctx := context.Background()
	r := newRaceRig(t)
	stale := r.seen(t)
	if _, err := r.other.Claim(ctx, "inc-live", r.bob, stale); err != nil {
		t.Fatal(err)
	}
	if err := r.other.Release(ctx, "inc-live", r.bob, r.seen(t)); err != nil {
		t.Fatal(err)
	}
	if v := r.seen(t); v <= stale+1 {
		t.Errorf("认领、放手各让版本前进一次：%d → %d", stale, v)
	}
	if _, err := r.first.Claim(ctx, "inc-live", r.alice, stale); !errors.Is(err, ErrOwnerChanged) {
		t.Fatalf("停在最初的认领应按处理人已变失败：%v", err)
	}
	if _, err := r.first.Claim(ctx, "inc-live", r.alice, r.seen(t)); err != nil {
		t.Fatalf("对照：带最新版本认领照常：%v", err)
	}
}

// 真并发：多个人带着同一个版本同时认领，只有一个成功、只发一次活动、只记一条时间线
func TestFlow_ConcurrentClaimsOnlyOneWins(t *testing.T) {
	ctx := context.Background()
	s, db := setup(t)
	var mu sync.Mutex
	var published []aiops.IncidentActivity
	s.SubscribeActivity(func(a aiops.IncidentActivity) {
		mu.Lock()
		published = append(published, a)
		mu.Unlock()
	})
	users := []int64{userID(t, db, "alice"), userID(t, db, "bob")}
	before := timelineCount(t, db, "inc-live")
	const n = 8
	start := make(chan struct{})
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = s.Claim(ctx, "inc-live", users[i%len(users)], 0)
		}(i)
	}
	close(start)
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrOwnerChanged):
			t.Errorf("输的一方按处理人已变失败：%v", err)
		}
	}
	if won != 1 {
		t.Errorf("只有一个认领成功：%d", won)
	}
	if len(published) != 1 {
		t.Errorf("只发一次活动：%d", len(published))
	}
	if got := timelineCount(t, db, "inc-live"); got != before+1 {
		t.Errorf("只记一条时间线：%d → %d", before, got)
	}
}
