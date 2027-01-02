package repo_test

import (
	"context"
	"errors"
	"fmt"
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
