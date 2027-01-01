package sqlite

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 123 版：按天的统计。空库与第 122 版的已有库升级后都存得下、读得回；已有的小时还在，按份清理走得上索引
func TestMigrate_DayStats(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	hours := &hourStatsDialect{}
	saveHour := func(conn *sql.DB, part string, h time.Time) {
		t.Helper()
		q, args := hours.Save(&database.HourStatsRow{Payload: []byte{1}, ComputedAt: h, HourStatsKey: database.HourStatsKey{ClusterID: "c1", Part: part, Hour: h, Scheme: 1, SourceRows: 5}})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	existing := openTestDBAt(t, 122)
	saveHour(existing, "services", day)
	saveHour(existing, "operations", day)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 122 版升级: %v", err)
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM hour_stats`); n != "2" {
		t.Errorf("升级之后已有的小时剩 %s 行", n)
	}
	d := &dayStatsDialect{}
	for label, conn := range map[string]*sql.DB{"第 122 版的已有库": existing, "空库": openLatestTestDB(t)} {
		save := func(at time.Time, rows int64, hours int, payload []byte) {
			t.Helper()
			q, args := d.Save(&database.DayStatsRow{Payload: payload, ComputedAt: at.Add(25 * time.Hour),
				DayStatsKey: database.DayStatsKey{ClusterID: "c1", Part: "services", Day: at, Scheme: 1001, SourceRows: rows, Hours: hours}})
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatalf("%s：%v", label, err)
			}
		}
		save(day, 5, 3, []byte{1, 2})
		save(day, 9, 24, []byte{3})
		save(day.Add(-24*time.Hour), 2, 1, []byte{4})
		q, args := d.Load("c1", "services", day, day.Add(24*time.Hour))
		got, err := d.ScanRow(conn.QueryRow(q, args...))
		if err != nil {
			t.Fatalf("%s：%v", label, err)
		}
		if !got.Day.Equal(day) || got.Hours != 24 || got.SourceRows != 9 || got.Scheme != 1001 || !bytes.Equal(got.Payload, []byte{3}) || !got.ComputedAt.Equal(day.Add(25*time.Hour)) {
			t.Errorf("%s：%+v", label, got)
		}
		q, args = d.DeleteBefore(day)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
		if n := scalar(t, conn, `SELECT COUNT(*) FROM day_stats`); n != "1" {
			t.Errorf("%s：清理之后剩 %s 天", label, n)
		}
		q, args = hours.DeleteBefore("operations", day)
		var plan string
		var id, parent, unused int
		if err := conn.QueryRow("EXPLAIN QUERY PLAN "+q, args...).Scan(&id, &parent, &unused, &plan); err != nil || !strings.Contains(plan, "idx_hour_stats_part_hour") {
			t.Errorf("%s：按份清理 %q %v", label, plan, err)
		}
	}
}
