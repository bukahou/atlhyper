package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 80 版：登记从 github_repo_services 搬到 code_registrations（以服务为中心）。第 79 版的已有库：各条照搬、环境原样、子目录为空；
// 同一个（服务，环境）对了两个仓库的留最早登记的；旧表删掉。空库与已有库都能写、同一个（服务，环境）只能一行；Down 搬回
func TestMigrate_CodeRegistrations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 79); err != nil {
		t.Fatalf("迁到第 79 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO github_repo_services (repo, namespace, service, environment, created_at) VALUES
		('example-org/shop', 'shop', 'checkout', NULL, '2026-12-01T00:00:00Z'),
		('example-org/shop', 'shop', 'checkout', 'prod', '2026-12-02T00:00:00Z'),
		('example-org/shop', 'shop', 'gateway', '', '2026-12-03T00:00:00Z'),
		('example-org/later', 'shop', 'cart', NULL, '2026-12-05T00:00:00Z'),
		('example-org/first', 'shop', 'cart', NULL, '2026-12-04T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 79 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT count(*) FROM code_registrations`); got != "4" {
		t.Errorf("四个（服务，环境）四行，实际 %s", got)
	}
	if got := scalar(t, existing, `SELECT repo || '|' || ifnull(environment, 'NULL') || '|' || subdir || '|' || created_at FROM code_registrations WHERE service = 'checkout' AND environment IS NULL`); got != "example-org/shop|NULL||2026-12-01T00:00:00Z" {
		t.Errorf("各环境都算的照搬：%q", got)
	}
	if got := scalar(t, existing, `SELECT ifnull(environment, 'NULL') FROM code_registrations WHERE service = 'gateway'`); got != "" {
		t.Errorf("空串环境原样：%q", got)
	}
	if got := scalar(t, existing, `SELECT repo FROM code_registrations WHERE service = 'cart'`); got != "example-org/first" {
		t.Errorf("同一个服务对了两个仓库，留最早登记的：%q", got)
	}
	if got := scalar(t, existing, `SELECT count(*) FROM sqlite_master WHERE name = 'github_repo_services'`); got != "0" {
		t.Error("旧表删掉")
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 79 版的已有库": existing, "空库": fresh} {
		ins := func(env any) error {
			_, err := db.Exec(`INSERT INTO code_registrations (namespace, service, environment, repo, created_at, updated_at)
				VALUES ('web', 'front', ?, 'example-org/web', '2026-12-06T00:00:00Z', '2026-12-06T00:00:00Z')`, env)
			return err
		}
		for _, env := range []any{nil, "", "dev"} {
			if err := ins(env); err != nil {
				t.Errorf("%s：环境 %v 应可写：%v", name, env, err)
			}
			if ins(env) == nil {
				t.Errorf("%s：同一个（服务，环境 %v）只能一行", name, env)
			}
		}
	}
	if _, err := p.DownTo(ctx, 79); err != nil {
		t.Fatalf("退回第 79 版: %v", err)
	}
	if got := scalar(t, existing, `SELECT count(*) FROM github_repo_services`); got != "7" {
		t.Errorf("Down 搬回（4 条 + 后写的 3 条），实际 %s", got)
	}
	if got := scalar(t, existing, `SELECT ifnull(environment, 'NULL') FROM github_repo_services WHERE service = 'checkout' AND repo = 'example-org/shop' ORDER BY created_at LIMIT 1`); got != "NULL" {
		t.Errorf("Down 环境原样：%q", got)
	}
}
