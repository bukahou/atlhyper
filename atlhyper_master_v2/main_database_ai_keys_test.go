package atlhyper_master_v2

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/schema"
	"AtlHyper/common/crypto"
)

// oldModel 第 104 版库里的一个模型：厂商、地址、密钥都在它自己那一行；sealedWith 为空 = 没有密钥
type oldModel struct {
	name, provider, address, secret, sealedWith, roles string
	tokens                                             int
}

// databaseAt104 一个停在第 104 版的库，带着这几个模型（编号从 1 起），后台用途的备用指着第 2 个
func databaseAt104(t *testing.T, models []oldModel) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), 104); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range models {
		sealed := ""
		if m.sealedWith != "" {
			enc, err := crypto.NewEncryptor(m.sealedWith)
			if err != nil {
				t.Fatal(err)
			}
			if sealed, err = enc.Encrypt(m.secret); err != nil {
				t.Fatal(err)
			}
		}
		exec(`INSERT INTO ai_providers (name, provider, api_key, model, base_url, description, roles, total_requests, total_tokens, created_at, updated_at, created_by, updated_by)
			VALUES (?, ?, ?, ?, ?, '', ?, 3, ?, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 1, 1)`, m.name, m.provider, sealed, "model-of-"+m.name, m.address, m.roles, m.tokens)
	}
	exec(`INSERT INTO ai_role_budget (role, fallback_provider_id, updated_at) VALUES ('background', 2, '2026-12-01T00:00:00Z')`)
	return path
}

// 升级后的第一次启动：同一把密钥的几个模型合成一把，不同的、解不开的各留各的；
// 模型的编号、用途、用量、预算里的备用都不变，密钥都不用重填。再启动不再合
func TestOpenMainDatabase_ModelsShareOneKeyAfterUpgrade(t *testing.T) {
	const a, b, unknown = mainDBKeyA, mainDBKeyB, "key-c-placeholder-not-real-0123456789abcdef"
	same := func(name, roles string, tokens int) oldModel {
		return oldModel{name, "anthropic", "", mainDBAPI, a, roles, tokens}
	}
	for name, c := range map[string]struct {
		models   []oldModel
		key      string
		previous []string
		groups   [][]string // 哪些模型用同一把
		lost     string     // 解不开密钥的那个模型
	}{
		"三个模型同一把": {models: []oldModel{same("haiku", `["background"]`, 10), same("sonnet", `["analysis"]`, 20), same("opus", `["chat"]`, 30)}, key: a,
			groups: [][]string{{"haiku", "sonnet", "opus"}}},
		"两把不同的": {models: []oldModel{same("one", "[]", 1), {"two", "anthropic", "", mainDBAPI + "-2", a, "[]", 2}, same("three", "[]", 3)}, key: a,
			groups: [][]string{{"one", "three"}, {"two"}}},
		"有没密钥的（集群身份）": {models: []oldModel{same("keyed", "[]", 1), {"cluster-1", "anthropic", "", "", "", "[]", 2}, {"cluster-2", "anthropic", "", "", "", "[]", 3}, {"local", "ollama", "http://ollama.example.com", "", "", "[]", 4}}, key: a,
			groups: [][]string{{"keyed"}, {"cluster-1", "cluster-2"}, {"local"}}},
		"有一个解不开": {models: []oldModel{same("one", "[]", 1), {"lost", "anthropic", "", mainDBAPI, unknown, "[]", 2}, same("three", "[]", 3)}, key: a,
			groups: [][]string{{"one", "three"}, {"lost"}}, lost: "lost"},
		"地址或厂商不同的不合，只差末尾斜杠的合": {models: []oldModel{{"v1", "openai", "https://api.example.com/v1", mainDBAPI, a, "[]", 1}, {"v1-slash", "openai", "https://api.example.com/v1/", mainDBAPI, a, "[]", 2},
			{"v2", "openai", "https://api.example.com/v2", mainDBAPI, a, "[]", 3}, {"other", "gemini", "https://api.example.com/v1", mainDBAPI, a, "[]", 4}}, key: a,
			groups: [][]string{{"v1", "v1-slash"}, {"v2"}, {"other"}}},
		"升级时正好换加密密钥": {models: []oldModel{same("one", "[]", 1), {"two", "anthropic", "", mainDBAPI, b, "[]", 2}}, key: b, previous: []string{a},
			groups: [][]string{{"one", "two"}}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			path := databaseAt104(t, c.models)
			db, err := openMainDBKeepOpen(t, mainDBConfig(path, c.key, c.previous...))
			if err != nil {
				t.Fatal(err)
			}
			check := func(db *database.DB) {
				t.Helper()
				list, err := db.AIProvider.List(ctx)
				if err != nil || len(list) != len(c.models) {
					t.Fatalf("模型一个不少：%v %d", err, len(list))
				}
				byKey := map[int64][]string{}
				var order []int64
				for i, p := range list {
					was := c.models[i]
					secret := was.secret
					if was.name == c.lost {
						secret = ""
					}
					if p.ID != int64(i+1) || p.Name != was.name || p.Model != "model-of-"+was.name || p.Provider != was.provider || p.APIKey != secret ||
						p.TotalRequests != 3 || p.TotalTokens != int64(was.tokens) || (len(p.Roles) == 0) != (was.roles == "[]") {
						t.Errorf("%s：%+v", was.name, p)
					}
					if byKey[p.KeyID] == nil {
						order = append(order, p.KeyID)
					}
					byKey[p.KeyID] = append(byKey[p.KeyID], p.Name)
				}
				groups := make([][]string, len(order))
				for i, id := range order {
					groups[i] = byKey[id]
				}
				if !slices.EqualFunc(groups, c.groups, slices.Equal[[]string]) {
					t.Errorf("用同一把的：%v，want %v", groups, c.groups)
				}
				keys, err := db.AIKey.List(ctx)
				if err != nil || len(keys) != len(c.groups) {
					t.Errorf("密钥 %d 把，want %d：%v", len(keys), len(c.groups), err)
				}
				for _, k := range keys {
					if k.Unreadable != (c.lost != "" && byKey[k.ID][0] == c.lost) {
						t.Errorf("解不开的标明：%+v", k)
					}
				}
				if budget, err := db.AIRoleBudget.Get(ctx, "background"); err != nil || budget.FallbackProviderID == nil || *budget.FallbackProviderID != 2 {
					t.Errorf("预算里的备用不变：%+v %v", budget, err)
				}
			}
			check(db)

			// 之后人自己又加了一把一样的：再启动不替他合
			twin := &database.AIProvider{Name: "twin", Model: "m"}
			first, _ := db.AIProvider.GetByID(ctx, 1)
			if err := database.AddModelWithKey(ctx, db, &database.AIKey{Provider: first.Provider, BaseURL: first.BaseURL, APIKey: first.APIKey}, twin); err != nil {
				t.Fatal(err)
			}
			db.Conn.Close()
			again, err := openMainDBForTest(t, mainDBConfig(path, c.key, c.previous...))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := again.AIProvider.GetByID(ctx, twin.ID); err != nil || got.KeyID != twin.KeyID {
				t.Errorf("再启动不该再合：%+v %v", got, err)
			}
			if err := again.AIProvider.Delete(ctx, twin.ID); err != nil {
				t.Fatal(err)
			}
			if ok, err := again.AIKey.DeleteUnused(ctx, twin.KeyID); !ok || err != nil {
				t.Fatal(err)
			}
			check(again)
		})
	}
}

// 空库：没有密钥，也没有「还没合过」的记号
func TestOpenMainDatabase_NewDatabaseHasNothingToMerge(t *testing.T) {
	db, err := openMainDBForTest(t, mainDBConfig(filepath.Join(t.TempDir(), "master.db"), mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := db.AIKey.List(context.Background())
	pending, settingErr := db.Settings.Get(context.Background(), "ai_keys.merge_pending")
	if err != nil || settingErr != nil || len(keys) != 0 || pending != nil {
		t.Errorf("%v %v %+v %+v", err, settingErr, keys, pending)
	}
}
