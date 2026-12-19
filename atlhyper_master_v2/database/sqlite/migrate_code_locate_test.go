package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 79 版：镜像标注缓存与版本历史两张新表。空库与第 78 版的已有库都能写；同一个（摘要，平台）、同一个落点的同一个摘要各只能一行；Down 删掉
func TestMigrate_ImageMetaWorkloadRevisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 78); err != nil {
		t.Fatalf("迁到第 78 版: %v", err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 78 版升级: %v", err)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 78 版的已有库": existing, "空库": fresh} {
		meta := func() error {
			_, err := db.Exec(`INSERT INTO image_meta (digest, platform, repository, status, fetched_at) VALUES ('sha256:aa', '', 'ghcr.io/example-org/checkout', 'ok', '2026-12-20T00:00:00Z')`)
			return err
		}
		if err := meta(); err != nil {
			t.Errorf("%s：image_meta 应可写：%v", name, err)
		}
		if meta() == nil {
			t.Errorf("%s：同一个（摘要，平台）只能一行", name)
		}
		rev := func() error {
			_, err := db.Exec(`INSERT INTO workload_revisions (cluster_id, k8s_namespace, kind, workload, container, digest, image_ref, first_seen, last_seen)
				VALUES ('cluster-a', 'shop', 'Deployment', 'checkout', 'app', 'sha256:aa', 'ghcr.io/example-org/checkout:dev-0123456', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z')`)
			return err
		}
		if err := rev(); err != nil {
			t.Errorf("%s：workload_revisions 应可写：%v", name, err)
		}
		if rev() == nil {
			t.Errorf("%s：同一个落点的同一个摘要只能一行", name)
		}
	}
	if _, err := p.DownTo(ctx, 78); err != nil {
		t.Fatalf("退回第 78 版: %v", err)
	}
	if got := scalar(t, existing, `SELECT count(*) FROM sqlite_master WHERE name IN ('image_meta', 'workload_revisions')`); got != "0" {
		t.Errorf("Down 后两张表都没了，实际还剩 %s 张", got)
	}
}
