package sqlite

import (
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 迁移 00114 用 SQL 的 lower(trim())、程序用 NormalizeEmail 写名单上的邮箱：两边写成一样，后面才对得上。只有 A–Z 变小写
func TestNormalizeEmail_SameAsTheMigration(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 1)
	for raw, want := range map[string]string{" Alice@Example.COM ": "alice@example.com", "ÉLISE@example.com": "Élise@example.com", "\u212Aate@example.com": "\u212Aate@example.com",
		"m\u0130ke@EXAMPLE.com": "m\u0130ke@example.com", "ΣΑΣ@example.com": "ΣΑΣ@example.com"} {
		var migrated string
		if err := db.QueryRow(`SELECT lower(trim(?))`, raw).Scan(&migrated); err != nil {
			t.Fatal(err)
		}
		if got := database.NormalizeEmail(raw); got != want || migrated != want {
			t.Errorf("%q：程序写成 %q，迁移写成 %q，应为 %q", raw, got, migrated, want)
		}
	}
}
