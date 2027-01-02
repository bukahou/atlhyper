package repo_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/model/command"
)

// 只差一个名额时同时签发两枚访问令牌：只成一枚
func TestConcurrent_APITokenLimit(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		account := createServiceAccount(t, db, fmt.Sprintf("bot-%d", round), 0)
		issue := func(hash string) func() error {
			return func() error {
				return db.APIToken.CreateWithinLimit(ctx, &database.APIToken{UserID: account.ID, Name: hash, TokenHash: fmt.Sprintf("%s-%d", hash, round), CreatedAt: notifyT0}, 1)
			}
		}
		oneWins(t, round, together(issue("a"), issue("b")), database.ErrAPITokenLimitReached)
	}
}

// 只差一个名额时同时加两段维护时间：只成一段
func TestConcurrent_MaintenanceWindowLimit(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	start, end := notifyT0, notifyT0.Add(time.Hour)
	for round := range concurrentRounds {
		add := func(name string) func() error {
			return func() error {
				return db.MaintenanceWindows.Create(ctx, &database.MaintenanceWindow{Name: name, Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end}, round+1)
			}
		}
		oneWins(t, round, together(add("换硬盘"), add("重启")), database.ErrMaintenanceWindowLimitReached)
	}
}

// 两个人同时改成同一个名字：只成一个
func TestConcurrent_Rename(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	first, second := createHuman(t, db, "alice").ID, createHuman(t, db, "bob").ID
	for round := range concurrentRounds {
		name := fmt.Sprintf("小明%d", round)
		oneWins(t, round, together(
			func() error { return db.LocalAccount.SetDisplayName(ctx, first, name) },
			func() error { return db.LocalAccount.SetDisplayName(ctx, second, name) },
		), database.ErrNameTaken)
	}
}

func planFor(id, target string, at time.Time) *database.ActionPlan {
	return &database.ActionPlan{ID: id, ClusterID: "c1", Source: "investigation", Title: "重启", ChangeJSON: "{}", CriteriaJSON: "[]",
		Status: "proposed", TargetKey: target, CreatedAt: at, UpdatedAt: at}
}

// 同一个对象同时提出两份方案：只留一份，另一个拿到的是先写进去的那一份的编号
func TestConcurrent_CreatePlanUnlessOpen(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		target, existing := fmt.Sprintf("shop/deployment/web-%d", round), make([]string, 2)
		create := func(i int) func() error {
			return func() (err error) {
				existing[i], err = db.ActionPlans.CreateUnlessOpen(ctx, planFor(fmt.Sprintf("plan-%d-%d", round, i), target, notifyT0),
					database.ActionPlanStep{At: notifyT0, Status: "proposed", Actor: "atlhyper"}, []string{"proposed"})
				return err
			}
		}
		for _, err := range together(create(0), create(1)) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		first, second := fmt.Sprintf("plan-%d-0", round), fmt.Sprintf("plan-%d-1", round)
		if got := [2]string(existing); got != [2]string{"", first} && got != [2]string{second, ""} {
			t.Errorf("第 %d 轮：已经有的是 %q", round, got)
		}
	}
}

// 回执存进历史与方案写下结论同时进行：恰好由后做完的那个看到另一边，补记一次，不会两边都没看到
func TestConcurrent_ReceiptMeetsConclusion(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	note := func(r database.PlanReceipt) (database.PlanReceiptNote, error) {
		if r.Plan.Status != "unverified" {
			return database.PlanReceiptNote{}, nil
		}
		return database.PlanReceiptNote{Step: database.ActionPlanStep{Status: r.Plan.Status, Actor: "atlhyper", Code: "late_receipt"}}, nil
	}
	for round := range concurrentRounds {
		planID, commandID := fmt.Sprintf("plan-%d", round), fmt.Sprintf("cmd-%d", round)
		plan := planFor(planID, fmt.Sprintf("shop/deployment/web-%d", round), notifyT0)
		plan.Status = "executing"
		if err := db.ActionPlans.Create(ctx, plan, database.ActionPlanStep{At: notifyT0, Status: "executing", Actor: "alice", CommandID: commandID}); err != nil {
			t.Fatal(err)
		}
		if err := db.Command.Create(ctx, &database.CommandHistory{CommandID: commandID, ClusterID: "c1", Action: command.ActionRestart, Status: command.StatusRunning, CreatedAt: notifyT0}); err != nil {
			t.Fatal(err)
		}
		concluded := *plan
		concluded.Status = "unverified"
		for _, err := range together(
			func() error {
				_, err := db.Command.RecordResult(ctx, database.ResultRecord{CommandID: commandID, Status: command.StatusSuccess, At: notifyT0, Note: note})
				return err
			},
			func() error {
				_, err := db.ActionPlans.Conclude(ctx, &concluded, "executing", database.ActionPlanStep{At: notifyT0, Status: "unverified", Actor: "atlhyper"}, note)
				return err
			},
		) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		steps, err := db.ActionPlans.Steps(ctx, planID)
		if err != nil {
			t.Fatal(err)
		}
		noted := 0
		for _, step := range steps {
			if step.Code == "late_receipt" {
				noted++
			}
		}
		if noted != 1 {
			t.Errorf("第 %d 轮：补记了 %d 次，应恰好一次", round, noted)
		}
	}
}

// 两个主控同时起来、各带着自己的集群：只登记一个，另一个得到「已经有了」
func TestConcurrent_RegisterFirstCluster(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for round := range concurrentRounds {
		if err := db.Settings.Delete(ctx, "cluster.first_registration"); err != nil {
			t.Fatal(err)
		}
		outcomes := make([]repo.FirstClusterOutcome, 2)
		register := func(i int) func() error {
			return func() (err error) {
				id := fmt.Sprintf("c%d-%d", round, i)
				outcomes[i], err = repo.RegisterFirstCluster(ctx, db, db.Engine.Dialect(), &database.Cluster{ClusterID: id, TokenHash: "hash-" + id, TokenPrefix: id})
				return err
			}
		}
		for _, err := range together(register(0), register(1)) {
			if err != nil {
				t.Errorf("第 %d 轮：%v", round, err)
			}
		}
		registered, err := db.Cluster.List(ctx)
		if err != nil || len(registered) != 1 {
			t.Errorf("第 %d 轮：登记了 %d 个，应恰好一个（%v）", round, len(registered), err)
		}
		if got := [2]repo.FirstClusterOutcome(outcomes); got != [2]repo.FirstClusterOutcome{repo.FirstClusterRegistered, repo.FirstClusterExists} &&
			got != [2]repo.FirstClusterOutcome{repo.FirstClusterExists, repo.FirstClusterRegistered} {
			t.Errorf("第 %d 轮：结果是 %q", round, got)
		}
		for _, c := range registered { // 下一轮又是从来没有登记过的样子
			if err := db.Cluster.Delete(ctx, c.ClusterID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// 删一把没有模型在用的密钥，同时接一个用它的模型、或把别的模型换成用它：要么没删，要么没接成，不会剩下一个指着没有了的密钥的模型
func TestConcurrent_DeleteKeyWhileModelTakesIt(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	other := &database.AIProvider{Name: "other", Provider: "ollama", Model: "m"}
	addModel(t, db, other)
	for round := range concurrentRounds {
		for what, take := range map[string]func(keyID int64) error{
			"新接": func(keyID int64) error {
				return db.AIProvider.Create(ctx, &database.AIProvider{Name: "new", KeyID: keyID, Model: "m"})
			},
			"换用": func(keyID int64) error {
				moved := *other
				moved.KeyID = keyID
				return db.AIProvider.Update(ctx, &moved)
			},
		} {
			key := &database.AIKey{Provider: "ollama", BaseURL: "http://ollama.example.test"}
			if err := db.AIKey.Create(ctx, key); err != nil {
				t.Fatal(err)
			}
			deleted := false
			results := together(
				func() (err error) { deleted, err = db.AIKey.DeleteUnused(ctx, key.ID); return err },
				func() error { return take(key.ID) },
			)
			refused := errors.Is(results[1], database.ErrAIKeyGone)
			if results[0] != nil || (results[1] != nil && !refused) || deleted != refused {
				t.Errorf("第 %d 轮，%s：删了 %v，接的那边 %v；删的那边 %v", round, what, deleted, results[1], results[0])
			}
		}
	}
	models, err := db.AIProvider.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		if key, err := db.AIKey.GetByID(ctx, m.KeyID); err != nil || key == nil {
			t.Errorf("模型 %d 指着已经没有的密钥 %d（%v）", m.ID, m.KeyID, err)
		}
	}
}
