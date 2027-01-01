package sqlite

import "testing"

// 第一次打开成功的时刻：已有库升级上来是空表（以前打没打开过由主控从历史里补），同一个域名只有一行、只往更早改
func TestMigrate_ProbeFirstOpened(t *testing.T) {
	for name, version := range map[string]int64{"空库": 0, "上一版": 92} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			if version > 0 {
				db = openTestDBAt(t, version)
			}
			if err := migrate(db); err != nil {
				t.Fatal(err)
			}
			if got := scalar(t, db, `SELECT COUNT(*) FROM probe_first_opened`); got != "0" {
				t.Errorf("升级上来是空的：%s", got)
			}
		})
	}
}
