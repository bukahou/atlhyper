package mysql

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database/mysql/schema"
	accountstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	programstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"
)

// 内核加了新的一步时这里会红：在 kernelSteps 里加一行，⛔ 不改已经发布的
func TestKernelSteps_AllOfThem(t *testing.T) {
	if a, p := len(accountstore.MySQL.Migrations()), len(programstore.MySQL.Migrations(programstore.ComponentMCPAccess)); a != 1 || p != 1 {
		t.Errorf("内核给的是 %d 步与 %d 步，这里各只做了第 1 步", a, p)
	}
}

func TestMigrate_EmptyDatabase(t *testing.T) {
	_, db := openEmpty(t)
	for range 2 { // 再来一次什么都不做
		if err := migrate(db.DB); err != nil {
			t.Fatal(err)
		}
	}
	want, err := codeSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := readSchemaVersion(context.Background(), db.DB); err != nil || got != want {
		t.Errorf("迁移后是第 %d 版（%v），代码认得第 %d 版", got, err, want)
	}
	if err := accountstore.CheckSchema(context.Background(), db.DB, accountstore.MySQL); err != nil {
		t.Error(err)
	}
	if err := programstore.CheckSchema(context.Background(), db.DB, programstore.MySQL, programstore.ComponentMCPAccess); err != nil {
		t.Error(err)
	}
	if got := db.text(`SELECT COUNT(*) FROM ai_role_budget`); got == "0" {
		t.Error("没有种子数据")
	}
	// 每张表、每一列文字的排序规则都是 utf8mb4_bin（goose 的与内核的不在内），不跟着库的默认走
	if got := db.text(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND collation_name <> 'utf8mb4_bin'
		AND table_name NOT LIKE 'idp_%' AND table_name <> 'goose_db_version'`); got != "0" {
		t.Errorf("有 %s 列文字的排序规则不是 utf8mb4_bin", got)
	}
}

// 第 1 版、内核的一步做到一半断掉：建好的留着，再启动一次接着做完
func TestMigrate_ResumesHalfWay(t *testing.T) {
	_, db := openEmpty(t)
	raw, err := schema.FS.ReadFile("00001_main.sql")
	if err != nil {
		t.Fatal(err)
	}
	statements := strings.Split(string(raw), ";\n")
	for _, statement := range statements[:len(statements)/2] {
		db.exec(statement)
	}
	db.exec(kernelSteps()[0].step.Statements[1])
	if err := migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	if got := db.text(`SELECT COUNT(*) FROM pending_recurrences`); got != "0" {
		t.Errorf("最后一张表里有 %s 行", got)
	}
}
