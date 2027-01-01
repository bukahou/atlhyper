package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/apm"
)

func openReports(t *testing.T) database.ConformanceReportRepository {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db.ConformanceReport
}

// storedMemory 每次存完才返回（测试里不起 goroutine）
func storedMemory(reports database.ConformanceReportRepository) *Memory {
	m := NewReportMemory().WithStore(reports)
	m.spawn = func(run func()) { run() }
	return m
}

// 主控重启：快照只带时刻与摘要时，用存下来的那份补成完整结果，不必等 Agent 下一次带完整的
func TestMemory_RestoreAfterRestart(t *testing.T) {
	reports := openReports(t)
	full := fullReport(baseService())
	storedMemory(reports).EnrichSnapshot("cluster-a", snapWith(full))

	restarted := storedMemory(reports)
	if err := restarted.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	later := checkedAt.Add(5 * time.Minute)
	same := snapWith(&apm.ConformanceReport{CheckedAt: later, WindowMinutes: 15, Digest: full.Digest})
	restarted.EnrichSnapshot("cluster-a", same)
	if got := same.OTel.Conformance; !got.Full || len(got.Services) != 1 || !got.CheckedAt.Equal(later) {
		t.Errorf("内容没变：补成完整的、时刻用这一份的：%+v", got)
	}

	// Agent 也刚重启、还没查完第一次：先用存下来的，时刻是存的那一次的
	fresh := storedMemory(reports)
	if err := fresh.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	empty := snapWith(&apm.ConformanceReport{WindowMinutes: 15})
	fresh.EnrichSnapshot("cluster-a", empty)
	if got := empty.OTel.Conformance; !got.Full || !got.CheckedAt.Equal(checkedAt) {
		t.Errorf("Agent 还没查完：用存下来的那次，时刻照实：%+v", got)
	}

	// 没存过的集群照旧「还没到」（阳性对照）
	other := snapWith(&apm.ConformanceReport{WindowMinutes: 15})
	fresh.EnrichSnapshot("cluster-b", other)
	if other.OTel.Conformance.Full {
		t.Errorf("没存过的不该有结果：%+v", other.OTel.Conformance)
	}
}

// 晚写到的旧结果不覆盖新的；同一次的再存一遍也行
func TestReportStore_KeepsNewest(t *testing.T) {
	reports := openReports(t)
	ctx := context.Background()
	for _, r := range []database.ConformanceReport{
		{ClusterID: "c1", CheckedAt: checkedAt, ReportJSON: `{"digest":"new"}`},
		{ClusterID: "c1", CheckedAt: checkedAt.Add(-time.Minute), ReportJSON: `{"digest":"old"}`},
	} {
		if err := reports.Save(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := reports.List(ctx)
	if err != nil || len(rows) != 1 || rows[0].ReportJSON != `{"digest":"new"}` || !rows[0].CheckedAt.Equal(checkedAt) {
		t.Errorf("应留着新的那份：%+v %v", rows, err)
	}
}

type brokenReports struct{ rows []*database.ConformanceReport }

func (b brokenReports) Save(context.Context, *database.ConformanceReport) error {
	return errors.New("disk full")
}
func (b brokenReports) List(context.Context) ([]*database.ConformanceReport, error) {
	return b.rows, nil
}

// 存不进去只影响重启后，不影响这一份快照；读出来的一行坏了只丢那一行
func TestMemory_StoreFailures(t *testing.T) {
	m := storedMemory(brokenReports{})
	s := snapWith(fullReport(baseService()))
	m.EnrichSnapshot("cluster-a", s)
	if !s.OTel.Conformance.Full {
		t.Error("存不进去时这一份快照照样是完整的")
	}
	m = storedMemory(brokenReports{rows: []*database.ConformanceReport{{ClusterID: "bad", CheckedAt: checkedAt, ReportJSON: "{"}, {ClusterID: "ok", CheckedAt: checkedAt, ReportJSON: `{"full":true,"digest":"d","services":[]}`}}})
	if err := m.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	ok := snapWith(&apm.ConformanceReport{WindowMinutes: 15})
	m.EnrichSnapshot("ok", ok)
	if !ok.OTel.Conformance.Full {
		t.Error("别的行照常恢复")
	}
}
