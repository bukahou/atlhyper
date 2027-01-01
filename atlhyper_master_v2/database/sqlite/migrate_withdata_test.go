package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

// droppedByMigration 迁移时有意删掉的表（下线的功能）→ 删它的那一版：升级后不在了是对的。
// 新的迁移要删表时在这里登记，否则升级测试会把它当成误删报出来
var droppedByMigration = map[string]int64{
	"deploy_history": 5,
	"deploy_config":  5,
	"ai_settings":    29,
	// 登记搬到 code_registrations（以服务为中心），数据随迁移搬过去
	"github_repo_services": 80,
	// 名单搬进 users：还没注册的一行就是一个加过的邮箱
	"preapproved_emails": 114,
	// 集群风险分每分钟一点的历史：没有地方读
	"aiops_risk_history": 124,
	// 旧部署器的「哪个仓库管哪个部署」：没有地方写
	"repo_config": 125,
}

// unexpectedlyDropped 种过数据、升级后不见了、又没登记为有意删掉的表
func unexpectedlyDropped(seeded []string, exists func(table string) bool) []string {
	var out []string
	for _, table := range seeded {
		if _, dropped := droppedByMigration[table]; !dropped && !exists(table) {
			out = append(out, table)
		}
	}
	return out
}

func tableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// 每个旧版本的库里「每张表都有一行」时再升级到最新：升级不出错，还在的表数据还在，不见了的表只有登记过的那几张。
// 种的行按列的类型填（文字 "x"、数字 1），只为证明「有数据时迁移跑得过」，不代表业务上合法的数据
func TestMigrate_EveryVersionWithData(t *testing.T) {
	if withoutRace.Rerun(t, "TestMigrate_EveryVersionWithData") {
		return
	}
	t.Parallel()
	versions := schemaVersions(t)
	latest := versions[len(versions)-1]
	for _, v := range versions[:len(versions)-1] {
		t.Run(fmt.Sprintf("from_v%d", v), func(t *testing.T) {
			t.Parallel()
			db := openTestDBAt(t, v)
			seeded := seedEveryTable(t, db)
			if len(seeded) < 10 {
				t.Fatalf("第 %d 版只种了 %d 张表，种数据的办法可能失效了", v, len(seeded))
			}
			if err := migrate(db); err != nil {
				t.Fatalf("从第 %d 版（有数据）升级: %v", v, err)
			}
			if got := schemaVersion(t, db); got != latest {
				t.Fatalf("版本 = %d, want %d", got, latest)
			}
			exists := func(table string) bool { return tableExists(t, db, table) }
			if lost := unexpectedlyDropped(seeded, exists); len(lost) > 0 {
				t.Errorf("从第 %d 版升级后这些表不见了（不是登记过的有意删除）：%v", v, lost)
			}
			for _, table := range seeded {
				if !exists(table) {
					continue
				}
				var n int
				if err := db.QueryRow(`SELECT COUNT(*) FROM "` + table + `"`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n == 0 {
					t.Errorf("从第 %d 版升级后 %s 的数据没了", v, table)
				}
			}
		})
	}
}

// seedOverrides 带 CHECK 约束、又没有默认值的列：填一个合法的值（表.列 → 值）
var seedOverrides = map[string]any{
	"auth_sessions.method": "password", // CHECK 只认 password / oidc，又没有默认值
	"account_mails.status": "success",  // CHECK 只认 sending / success / failed，没有默认值
	"users.kind":           "social",   // 种类没有默认值；另外两种不许有稳定键
	"machines.token_hash":  "",         // 可空的列都填上，所以是吊销过的：散列必须是空的
	// 种类只认 once / weekly；一次性的要有先后对的起止
	"maintenance_windows.kind":      "once",
	"maintenance_windows.starts_at": "2026-01-05T03:00:00Z",
	"maintenance_windows.ends_at":   "2026-01-05T04:00:00Z",
}

// seedEveryTable 每张业务表插一行（外键检查关掉：只验证迁移本身），返回插了的表
func seedEveryTable(t *testing.T, db *sql.DB) []string {
	t.Helper()
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	var seeded []string
	for _, table := range tables {
		cols, err := db.Query(`SELECT name, type, "notnull", dflt_value, pk = 1 AND (SELECT max(pk) FROM pragma_table_info(?1)) = 1 FROM pragma_table_info(?1)`, table)
		if err != nil {
			t.Fatal(err)
		}
		var names, marks []string
		var args []any
		for cols.Next() {
			var name, typ string
			var notNull, pk int
			var dflt sql.NullString
			if err := cols.Scan(&name, &typ, &notNull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			// 单独一列的 INTEGER PRIMARY KEY 自增（几列合起来的不会）；有默认值的列用默认值（带 CHECK 的枚举列多半有默认值）；
			// 可空的列也填上，好让改这些列的数据修正有数据可跑
			if (pk == 1 && strings.EqualFold(typ, "INTEGER")) || dflt.Valid {
				continue
			}
			if v, ok := seedOverrides[table+"."+name]; ok {
				names, marks, args = append(names, `"`+name+`"`), append(marks, "?"), append(args, v)
				continue
			}
			names = append(names, `"`+name+`"`)
			marks = append(marks, "?")
			switch u := strings.ToUpper(typ); {
			case strings.Contains(u, "INT"):
				args = append(args, 1)
			case strings.Contains(u, "REAL") || strings.Contains(u, "FLOA") || strings.Contains(u, "DOUB"):
				args = append(args, 1.0)
			default:
				// 时间列也是文字：用合法的 RFC 3339，免得读时间的迁移出错
				if strings.HasSuffix(name, "_at") || name == "timestamp" {
					args = append(args, "2026-12-01T00:00:00Z")
				} else {
					args = append(args, "x")
				}
			}
		}
		cols.Close()
		q := `INSERT INTO "` + table + `" DEFAULT VALUES`
		if len(names) > 0 {
			q = `INSERT INTO "` + table + `" (` + strings.Join(names, ", ") + `) VALUES (` + strings.Join(marks, ", ") + `)`
		}
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("给 %s 插一行: %v", table, err)
		}
		seeded = append(seeded, table)
	}
	return seeded
}
