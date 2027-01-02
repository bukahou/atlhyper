package database_test

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
)

// 填了连接地址、类型却是本机一个文件的那种（多半忘了改类型）：不悄悄把数据写进本机文件
func TestCheck_AddressForLocalFileKind(t *testing.T) {
	cfg := databasetest.Empty(t)
	engine, err := database.EngineFor(cfg.Type)
	if err != nil {
		t.Fatal(err)
	}
	if !engine.KeptInLocalFile() {
		t.Skip("这一种要连接地址")
	}
	cfg.DSN = "alice:test-only-password@tcp(db.example.com:3306)/atlhyper"
	err = cfg.Check(engine)
	if err == nil || !strings.Contains(err.Error(), "MASTER_DB_DSN") || !strings.Contains(err.Error(), "MASTER_DB_TYPE") || strings.Contains(err.Error(), "test-only-password") {
		t.Errorf("得到 %v", err)
	}
	cfg.DSN = " "
	if err := cfg.Check(engine); err != nil {
		t.Errorf("没填地址的照旧：%v", err)
	}
}
