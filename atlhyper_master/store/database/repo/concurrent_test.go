package repo_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// SQLite 同一时刻只有一个写；别的数据库几个写一起进行。下面几条让两个人真的同时来，每种数据库的结果都要一样：
// 该成一个的只成一个，没成的那个得到的是说得清的原因，不是数据库的报错

const concurrentRounds = 20

// together 几件同时开始，等都做完，按次序给各自的错误
func together(jobs ...func() error) []error {
	results := make([]error, len(jobs))
	start := make(chan struct{})
	var done sync.WaitGroup
	for i, job := range jobs {
		done.Go(func() {
			<-start
			results[i] = job()
		})
	}
	close(start)
	done.Wait()
	return results
}

// oneWins 恰好一个成、别的都是 want
func oneWins(t *testing.T, round int, results []error, want error) {
	t.Helper()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
		} else if !errors.Is(err, want) {
			t.Errorf("第 %d 轮：没成的那个应是「%v」，是 %v", round, want, err)
		}
	}
	if won != 1 {
		t.Errorf("第 %d 轮：成了 %d 个，应恰好一个：%v", round, won, results)
	}
}

// 只有两个管理员时同时互相降级：至少留一个
func TestConcurrent_LastAdminStays(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	first, second := createSocial(t, db, "Alice", "sub-1").ID, createSocial(t, db, "Bob", "sub-2").ID
	for round := range concurrentRounds {
		for _, id := range []int64{first, second} {
			if err := db.User.ChangeRole(ctx, id, database.UserRoleAdmin); err != nil {
				t.Fatal(err)
			}
		}
		oneWins(t, round, together(
			func() error { return db.User.ChangeRole(ctx, first, 0) },
			func() error { return db.User.ChangeStatus(ctx, second, 0) },
		), database.ErrLastActiveAdmin)
		if err := db.User.ChangeStatus(ctx, second, database.UserStatusActive); err != nil {
			t.Fatal(err)
		}
	}
}

// 同时登记同名的机器：只登记一台，另一个得到「已经有了」；只差一个名额时同时登记两台：只成一台
func TestConcurrent_RegisterMachine(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		cluster := fmt.Sprintf("c%d", round)
		register := func(id, name string, limit int) func() error {
			return func() error { return db.Machine.Create(ctx, newTestMachine(cluster+id, cluster, name), limit) }
		}
		oneWins(t, round, together(register("-a", "node-1", 10), register("-b", "node-1", 10)), database.ErrMachineExists)
		oneWins(t, round, together(register("-c", "node-2", 2), register("-d", "node-3", 2)), database.ErrMachineLimitReached)
	}
}

// 同一台机器同时开始两次静默：只记一条，两边都不报错
func TestConcurrent_BeginSilence(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		id := fmt.Sprintf("m%d", round)
		if err := db.Machine.Create(ctx, newTestMachine(id, "c1", id), 100); err != nil {
			t.Fatal(err)
		}
		begin := func() error { return db.Machine.BeginSilence(ctx, id, id, notifyT0) }
		for _, err := range together(begin, begin) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		if kept, err := db.Machine.ListSilences(ctx, id, 10); err != nil || len(kept) != 1 {
			t.Errorf("第 %d 轮：记了 %d 条，应是一条（%v）", round, len(kept), err)
		}
	}
}

// 同一起事件同时第一次认领：只成一个，另一个得到「别人先了一步」
func TestConcurrent_FirstClaim(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for round := range concurrentRounds {
		id := fmt.Sprintf("inc-%d", round)
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "warning", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		claim := func(user int64) func() error {
			return func() error {
				return db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: id, Owner: &database.IncidentOwner{IncidentID: id, UserID: user, Name: "alice", ClaimedAt: at},
					Timeline: &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at, EventType: "claimed", Detail: "{}"}})
			}
		}
		oneWins(t, round, together(claim(1), claim(2)), database.ErrOwnerVersionChanged)
	}
}

// 这一个小时只剩一封时同时寄两封：只记一封
func TestConcurrent_MailLimit(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		kind, ids := fmt.Sprintf("kind-%d", round), make([]int64, 2)
		begin := func(i int) func() error {
			return func() (err error) {
				ids[i], err = db.AccountMail.Begin(ctx, kind, notifyT0, notifyT0.Add(-time.Hour), 1)
				return err
			}
		}
		for _, err := range together(begin(0), begin(1)) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		if (ids[0] == 0) == (ids[1] == 0) {
			t.Errorf("第 %d 轮：应恰好记一封：%v", round, ids)
		}
	}
}

// 同时声明同一个共用组件：只记一条，另一个得到「已经有了」；只差一条就到上限时同时加两个：只成一个
func TestConcurrent_EntryComponent(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		cluster := fmt.Sprintf("c%d", round)
		add := func(name string, limit int) func() error {
			return func() error {
				_, err := db.EntryComponents.Create(ctx, &database.EntryComponent{ClusterID: cluster, Namespace: "edge", Kind: "Deployment", Name: name, CreatedAt: notifyT0}, limit)
				return err
			}
		}
		oneWins(t, round, together(add("gateway", 10), add("gateway", 10)), database.ErrEntryComponentExists)
		oneWins(t, round, together(add("tunnel", 2), add("proxy", 2)), database.ErrEntryComponentLimit)
		if kept, err := db.EntryComponents.List(ctx, cluster); err != nil || len(kept) != 2 {
			t.Errorf("第 %d 轮：记了 %d 条，应是两条（%v）", round, len(kept), err)
		}
	}
}

func createRule(t *testing.T, db *database.DB, name string) int64 {
	t.Helper()
	rule := &database.NotifyRule{Name: name, Enabled: true, MinSeverity: "low"}
	if err := db.NotifyRule.Create(context.Background(), rule); err != nil {
		t.Fatal(err)
	}
	return rule.ID
}

// ruleOrder 现在的次序；位置不是 1、2、3… 时算失败
func ruleOrder(t *testing.T, round int, db *database.DB) (ids []int64) {
	t.Helper()
	rules, err := db.NotifyRule.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i, rule := range rules {
		if rule.Position != i+1 {
			t.Errorf("第 %d 轮：第 %d 条的位置是 %d", round, i+1, rule.Position)
		}
		ids = append(ids, rule.ID)
	}
	return ids
}

// 同时加两条规则：都成，位置不一样
func TestConcurrent_CreateRules(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		add := func(name string) func() error {
			return func() error { return db.NotifyRule.Create(ctx, &database.NotifyRule{Name: name, MinSeverity: "low"}) }
		}
		for _, err := range together(add("生产"), add("测试")) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		if kept := ruleOrder(t, round, db); len(kept) != 2*(round+1) {
			t.Errorf("第 %d 轮：有 %d 条规则，应是 %d 条", round, len(kept), 2*(round+1))
		}
	}
}

// 重排时别人正在加一条：要么重排在先、新的排在最后，要么新的在先、重排说次序对不上，不会漏掉新的那一条
func TestConcurrent_ReorderWhileCreating(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		first, second := createRule(t, db, "生产"), createRule(t, db, "测试")
		added := &database.NotifyRule{Name: "兜底", MinSeverity: "low"}
		results := together(
			func() error { return db.NotifyRule.Reorder(ctx, []int64{second, first}) },
			func() error { return db.NotifyRule.Create(ctx, added) },
		)
		want := []int64{second, first, added.ID}
		if errors.Is(results[0], database.ErrNotifyRuleOrderMismatch) {
			want = []int64{first, second, added.ID}
		} else if results[0] != nil {
			t.Errorf("第 %d 轮：重排 %v", round, results[0])
		}
		if results[1] != nil {
			t.Errorf("第 %d 轮：加一条 %v", round, results[1])
		}
		if got := ruleOrder(t, round, db); !slices.Equal(got, want) {
			t.Errorf("第 %d 轮：次序是 %v，应是 %v（重排 %v）", round, got, want, results[0])
		}
		for _, id := range want {
			if err := db.NotifyRule.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// 两个人同时重排成不同的次序：后做完的那个算数，不会两边各占几条
func TestConcurrent_ReorderTwice(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	forward := []int64{createRule(t, db, "生产"), createRule(t, db, "测试"), createRule(t, db, "兜底")}
	backward := slices.Clone(forward)
	slices.Reverse(backward)
	for round := range concurrentRounds {
		for _, err := range together(
			func() error { return db.NotifyRule.Reorder(ctx, forward) },
			func() error { return db.NotifyRule.Reorder(ctx, backward) },
		) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		if got := ruleOrder(t, round, db); !slices.Equal(got, forward) && !slices.Equal(got, backward) {
			t.Errorf("第 %d 轮：次序是 %v，两个人谁都没这样排", round, got)
		}
	}
}
