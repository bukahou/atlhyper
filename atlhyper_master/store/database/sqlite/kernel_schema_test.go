package sqlite

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"

	localstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	"github.com/bukahou/akasha/pkg/idp/sqlschema"
	mcpstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"

	"AtlHyper/atlhyper_master/store/database/sqlite/schema"
)

const (
	// localPasswordsVersion 建本地账号的表、把口令搬过去的那一版
	localPasswordsVersion = 110
	// programAccessVersion 建外部程序的连接的表的那一版
	programAccessVersion = 111
)

// kernelTables 身份内核自己的表：哪一份迁移建的、内核给的步骤、内核自己的核对
var kernelTables = []struct {
	name    string
	version int64
	file    string
	steps   []sqlschema.Step
	check   func(ctx context.Context, db *sql.DB) error
}{
	{"本地账号", localPasswordsVersion, "00110_local_account_kernel.sql", localstore.SQLite.Migrations(),
		func(ctx context.Context, db *sql.DB) error { return localstore.CheckSchema(ctx, db, localstore.SQLite) }},
	{"外部程序的连接", programAccessVersion, "00111_program_access.sql", mcpstore.SQLite.Migrations(mcpstore.ComponentMCPAccess),
		func(ctx context.Context, db *sql.DB) error {
			return mcpstore.CheckSchema(ctx, db, mcpstore.SQLite, mcpstore.ComponentMCPAccess)
		}},
}

// 迁移里抄的建表语句与内核给的逐字相同。内核加了新的一步时这里会红：另写一份迁移，⛔ 不改已经发布的
func TestKernelSchema_SameAsTheKernel(t *testing.T) {
	for _, k := range kernelTables {
		t.Run(k.name, func(t *testing.T) {
			if len(k.steps) != 1 {
				t.Fatalf("内核有 %d 步建表，这里只抄了第 1 步", len(k.steps))
			}
			want := strings.Join(k.steps[0].Statements, ";\n") + ";\n"
			raw, err := fs.ReadFile(schema.FS, k.file)
			if err != nil {
				t.Fatal(err)
			}
			_, rest, begun := strings.Cut(string(raw), "-- kernel:begin\n")
			ours, _, ended := strings.Cut(rest, "-- kernel:end\n")
			if !begun || !ended {
				t.Fatal("找不到抄来的那一段")
			}
			if ours != want {
				t.Errorf("与内核给的不同：\n%s\n应为：\n%s", ours, want)
			}
		})
	}
}

// 内核核对得过：表建好了、版本对；还没升到那一版的库核对不过
func TestKernelSchema_PassesTheKernelsCheck(t *testing.T) {
	for _, k := range kernelTables {
		t.Run(k.name, func(t *testing.T) {
			db, _ := openLikeMaster(t, k.version-1)
			ctx := context.Background()
			if err := k.check(ctx, db); err == nil {
				t.Error("还没建表时应当核对不过")
			}
			if err := migrate(db); err != nil {
				t.Fatal(err)
			}
			if err := k.check(ctx, db); err != nil {
				t.Error(err)
			}
		})
	}
}
