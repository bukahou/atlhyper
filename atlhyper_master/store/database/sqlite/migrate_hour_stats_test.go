package sqlite

import (
	"bytes"
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 92 版：按整点小时的统计。空库与第 91 版的已有库升级后都存得下、读得回；同一行再存是覆盖，内容为空也读得回
func TestMigrate_HourStats(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 91)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 91 版升级: %v", err)
	}
	d := &hourStatsDialect{}
	hour := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	for label, conn := range map[string]*sql.DB{"第 91 版的已有库": existing, "空库": openLatestTestDB(t)} {
		save := func(h time.Time, rows int64, payload []byte) {
			t.Helper()
			q, args := d.Save(&database.HourStatsRow{Payload: payload, ComputedAt: h.Add(time.Hour),
				HourStatsKey: database.HourStatsKey{ClusterID: "c1", Part: "services", Hour: h, Scheme: 1, SourceRows: rows}})
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatalf("%s：%v", label, err)
			}
		}
		save(hour, 5, []byte{1, 2})
		save(hour, 6, []byte{3})
		save(hour.Add(-time.Hour), 0, nil)
		save(hour.Add(time.Hour), 9, []byte{4})
		q, args := d.Load("c1", "services", hour.Add(-time.Hour), hour.Add(time.Hour))
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		var got []database.HourStatsRow
		for rows.Next() {
			r, err := d.ScanRow(rows)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, r)
		}
		rows.Close()
		if len(got) != 2 || !got[0].Hour.Equal(hour.Add(-time.Hour)) || len(got[0].Payload) != 0 || !bytes.Equal(got[1].Payload, []byte{3}) || got[1].SourceRows != 6 {
			t.Errorf("%s：%+v", label, got)
		}
		q, args = d.DeleteBefore("services", hour)
		if res, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		} else if n, _ := res.RowsAffected(); n != 1 {
			t.Errorf("%s：删了 %d 行", label, n)
		}
	}
}
