package repo

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
)

// breakOff 照原来的语句读出第一行，接着就断开（abs 对最小的整数报溢出）
func breakOff(query string, args []any) (string, []any) {
	return `SELECT q.* FROM (` + query + `) q JOIN (SELECT 1 AS n UNION ALL SELECT 2) ON CASE n WHEN 2 THEN abs(-9223372036854775807 - 1) ELSE 1 END`, args
}

type brokenModels struct {
	database.AIProviderModelDialect
}

func (d brokenModels) SelectAll() (string, []any) {
	return breakOff(d.AIProviderModelDialect.SelectAll())
}
func (d brokenModels) SelectByProvider(provider string) (string, []any) {
	return breakOff(d.AIProviderModelDialect.SelectByProvider(provider))
}

type brokenProviders struct{ database.AIProviderDialect }

func (d brokenProviders) SelectAll() (string, []any) {
	return breakOff(d.AIProviderDialect.SelectAll())
}

type brokenBudgets struct{ database.AIRoleBudgetDialect }

func (d brokenBudgets) SelectAll() (string, []any) {
	return breakOff(d.AIRoleBudgetDialect.SelectAll())
}

// 库读到一半断开：报错，⛔ 不拿已经读到的几行当成全部
func TestRead_BrokenOffIsNotTheWholeList(t *testing.T) {
	db, ctx := databasetest.Open(t), t.Context()
	d := db.Engine.Dialect()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	key := &database.AIKey{Provider: "anthropic", CreatedAt: now, UpdatedAt: now}
	if err := newAIKeyRepo(db.Conn, d.AIKey(), d.WriteTurn()).Create(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := newAIProviderRepo(db.Conn, d.AIProvider(), d.AIKey(), d.WriteTurn()).Create(ctx, &database.AIProvider{Name: "a", KeyID: key.ID, Model: "m", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := newAIRoleBudgetRepo(db.Conn, d.AIRoleBudget()).Upsert(ctx, &database.AIRoleBudget{Role: "chat", UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	models := newAIProviderModelRepo(db.Conn, brokenModels{d.AIProviderModel()})
	for name, read := range map[string]func() error{
		"型号清单":  func() error { _, err := models.ListAll(ctx); return err },
		"一家的型号": func() error { _, err := models.ListByProvider(ctx, "anthropic"); return err },
		"服务商清单": func() error {
			_, err := newAIProviderRepo(db.Conn, brokenProviders{d.AIProvider()}, d.AIKey(), d.WriteTurn()).List(ctx)
			return err
		},
		"各用途的预算": func() error {
			_, err := newAIRoleBudgetRepo(db.Conn, brokenBudgets{d.AIRoleBudget()}).ListAll(ctx)
			return err
		},
	} {
		if read() == nil {
			t.Errorf("%s：读到一半断开没有报错", name)
		}
	}
}
