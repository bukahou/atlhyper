package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 68 版：代码仓库登记与剖析带环境。第 67 版的已有库（一条登记、一次剖析）升级后：登记的环境为 NULL（各环境都算）、
// 剖析的环境为 NULL（不知道），读出来与以前一样；新旧库都能按环境登记、同一个仓库同一个服务的同一种登记只能有一行
func TestMigrate_RepoServicesProfilesEnv(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 67); err != nil {
		t.Fatalf("迁到第 67 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO github_repo_services (repo, namespace, service, created_at)
		VALUES ('example-org/shop', 'shop', 'checkout', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(`INSERT INTO profiles (id, cluster_id, namespace, service, pod, kind, seconds, requested_by, captured_at, tree_gz, top_json, size_bytes)
		VALUES ('p-old', 'cluster-a', 'shop', 'checkout', 'checkout-1', 'cpu', 10, 'admin', '2026-12-01T00:00:00Z', x'00', '{}', 1)`); err != nil {
		t.Fatal(err)
	}
	// 只升到第 68 版：第 80 版起登记搬到了 code_registrations（见 migrate_code_registrations_test.go）
	if _, err := p.UpTo(ctx, 68); err != nil {
		t.Fatalf("从第 67 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT ifnull(environment, 'NULL') FROM github_repo_services WHERE repo = 'example-org/shop'`); got != "NULL" {
		t.Errorf("旧登记的环境应为 NULL（各环境都算），实际 %q", got)
	}
	if got := scalar(t, existing, `SELECT created_at FROM github_repo_services WHERE repo = 'example-org/shop'`); got != "2026-12-01T00:00:00Z" {
		t.Errorf("旧登记的其余列应原样，实际 %q", got)
	}
	if got := scalar(t, existing, `SELECT ifnull(environment, 'NULL') FROM profiles WHERE id = 'p-old'`); got != "NULL" {
		t.Errorf("旧剖析的环境应为 NULL（不知道），实际 %q", got)
	}
	fresh := openTestDB(t)
	pf, err := goose.NewProvider(goose.DialectSQLite3, fresh, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pf.UpTo(ctx, 68); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 67 版的已有库": existing, "空库到第 68 版": fresh} {
		ins := func(env any) error {
			_, err := db.Exec(`INSERT INTO github_repo_services (repo, namespace, service, environment, created_at)
				VALUES ('example-org/web', 'shop', 'gateway', ?, '2026-12-02T00:00:00Z')`, env)
			return err
		}
		for _, env := range []any{nil, "", "dev", "prod"} {
			if err := ins(env); err != nil {
				t.Errorf("%s：环境 %v 的登记应可写：%v", name, env, err)
			}
		}
		for _, env := range []any{nil, "", "dev"} {
			if err := ins(env); err == nil {
				t.Errorf("%s：同一个仓库、服务、环境（%v）只能登记一行", name, env)
			}
		}
		if _, err := db.Exec(`INSERT INTO profiles (id, cluster_id, namespace, service, environment, pod, kind, seconds, requested_by, captured_at, tree_gz, top_json, size_bytes)
			VALUES ('p-new', 'cluster-a', 'shop', 'checkout', 'dev', 'checkout-2', 'cpu', 10, 'admin', '2026-12-02T00:00:00Z', x'00', '{}', 1)`); err != nil {
			t.Errorf("%s：剖析应可带环境写入：%v", name, err)
		}
	}
}
