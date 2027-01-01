package hourstats

import (
	"bytes"
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// storedDays 备齐三天、过一段时间之后 ClickHouse 少了 before 之前的；返回过期前存着的各份
func storedDays(t *testing.T) (*world, *database.DB, *Service, map[string]map[int64]database.HourStatsRow) {
	t.Helper()
	w := newWorld(testNow.Add(-3*24*time.Hour), testNow, 6)
	w.addHistory(testNow.Add(-3*24*time.Hour), testNow)
	db := openDB(t)
	s := newService(t, db, w, testNow)
	fillAll(t, s)
	return w, db, s, storedParts(t, db)
}

func storedParts(t *testing.T, db *database.DB) map[string]map[int64]database.HourStatsRow {
	t.Helper()
	out := map[string]map[int64]database.HourStatsRow{}
	for _, part := range append([]string{apm.HourPartOperations, apm.HourPartCalls, partLogs}, longParts...) {
		out[part] = hourRows(t, db, part)
	}
	return out
}

func sameRow(a, b database.HourStatsRow) bool {
	return a.Scheme == b.Scheme && a.SourceRows == b.SourceRows && bytes.Equal(a.Payload, b.Payload)
}

// 过了 ClickHouse 保留期的小时：服务、机器、网址照当时存的留着；接口、调用、日志照旧跟着 ClickHouse 走
func TestFrozen_ExpiredHoursStay(t *testing.T) {
	hour := testNow.Truncate(time.Hour).Add(-24 * time.Hour)
	for name, before := range map[string]time.Time{
		"过期到一半":          hour.Add(25 * time.Minute),
		"整个过期":           hour.Add(time.Hour),
		"ClickHouse 清空了": testNow.Add(time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			w, db, s, was := storedDays(t)
			w.expire(before)
			s.now = func() time.Time { return testNow.Add(checkEvery) }
			fillAll(t, s)
			// 重启之后读回目录再核对一遍也一样
			fillAll(t, newService(t, db, w, testNow.Add(2*checkEvery)))
			now := storedParts(t, db)
			for _, part := range longParts {
				for h, row := range was[part] {
					if !sameRow(now[part][h], row) {
						t.Fatalf("%s %s 变了：%d 份读数 → %d 份", part, time.Unix(h, 0).UTC(), row.SourceRows, now[part][h].SourceRows)
					}
				}
			}
			for _, part := range []string{apm.HourPartOperations, apm.HourPartCalls, partLogs} {
				if row := now[part][hour.Unix()]; row.SourceRows >= was[part][hour.Unix()].SourceRows {
					t.Errorf("%s 过期之后还是 %d 行", part, row.SourceRows)
				}
			}
		})
	}
}

// 取法换了版本：ClickHouse 里还有的小时重新算，过期了的照旧的留着
func TestFrozen_OlderScheme(t *testing.T) {
	w, db, _, was := storedDays(t)
	for _, part := range longParts {
		var old []database.HourStatsRow
		for _, row := range was[part] {
			row.Scheme = 0
			old = append(old, row)
		}
		if err := db.HourStats.Save(context.Background(), old); err != nil {
			t.Fatal(err)
		}
	}
	halfGone := testNow.Truncate(time.Hour).Add(-24 * time.Hour)
	w.expire(halfGone.Add(25 * time.Minute))
	fillAll(t, newService(t, db, w, testNow))
	now := storedParts(t, db)
	for _, part := range longParts {
		for h, row := range was[part] {
			got := now[part][h]
			if expired := h <= halfGone.Unix(); expired && row.SourceRows > 0 {
				if row.Scheme = 0; !sameRow(got, row) {
					t.Fatalf("%s %s 已经过期，却被换成了第 %d 版、%d 份读数", part, time.Unix(h, 0).UTC(), got.Scheme, got.SourceRows)
				}
			} else if got.Scheme != row.Scheme || got.SourceRows != row.SourceRows {
				t.Fatalf("%s %s 应按新的取法重新算：第 %d 版", part, time.Unix(h, 0).UTC(), got.Scheme)
			}
		}
	}
}

// 晚到的数据：还在保留期里的小时照旧更正
func TestFrozen_LateReadingsStillCount(t *testing.T) {
	w, db, s, was := storedDays(t)
	hour := testNow.Truncate(time.Hour).Add(-30 * time.Hour)
	w.readings = append(w.readings, fakeReading{hour.Add(time.Minute), "node-3", 7})
	w.visits = append(w.visits, fakeVisit{hour.Add(time.Minute), "shop/web", 1000, 0})
	w.spans = append(w.spans, fakeSpan{at: hour.Add(time.Minute), service: "late", ns: "shop", op: "GET /", durNs: 5e6})
	s.now = func() time.Time { return testNow.Add(checkEvery) }
	fillAll(t, s)
	now := storedParts(t, db)
	for _, part := range longParts {
		if row := now[part][hour.Unix()]; row.SourceRows != was[part][hour.Unix()].SourceRows+1 {
			t.Errorf("%s 晚到之后是 %d 份读数，原来 %d 份", part, row.SourceRows, was[part][hour.Unix()].SourceRows)
		}
	}
	if m := historyOf(t, now[history.PartMachines][hour.Unix()].Payload).Machines; len(m) != 3 {
		t.Errorf("晚到的那台机器没有算进去：%+v", m)
	}
}
