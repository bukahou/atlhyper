package sqlite

import (
	"context"
	"slices"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 升级后不见了的表只有登记过的那几张算有意删掉，其余一律报出来（误删了表测得出来）
func TestUnexpectedlyDropped(t *testing.T) {
	exists := map[string]bool{"users": true}
	got := unexpectedlyDropped([]string{"users", "ai_settings", "incidents"}, func(table string) bool { return exists[table] })
	if !slices.Equal(got, []string{"incidents"}) {
		t.Errorf("没登记的表不见了要报：%v", got)
	}
}

// 登记的每张表确实在那一版被删：前一版还在，那一版之后不在（名单不会过时）
func TestDroppedByMigration_Accurate(t *testing.T) {
	ctx := context.Background()
	for table, v := range droppedByMigration {
		db := openTestDB(t)
		p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.UpTo(ctx, v-1); err != nil {
			t.Fatal(err)
		}
		if !tableExists(t, db, table) {
			t.Errorf("%s 在第 %d 版之前就不在了", table, v)
		}
		if _, err := p.UpTo(ctx, v); err != nil {
			t.Fatal(err)
		}
		if tableExists(t, db, table) {
			t.Errorf("%s 在第 %d 版之后还在", table, v)
		}
	}
}
