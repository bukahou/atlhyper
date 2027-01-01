package query

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/log"
)

// 按服务那一条查询顺带取各服务最新一条的时间：日志量前 10 个仍是 TopServices，各服务（不只前 10 个）的最新时刻进 ServiceLatest；
// 没有服务名的不进 ServiceLatest
func TestGetSummary_ServiceLatest(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE agg(total INTEGER, errors INTEGER, warns INTEGER, infos INTEGER, debugs INTEGER, latest_at DATETIME)`)
	querytest.MustExec(t, db, `INSERT INTO agg VALUES (500, 0, 0, 500, 0, '2026-11-21 09:00:00')`)
	querytest.MustExec(t, db, `CREATE TABLE svc(name TEXT, cnt INTEGER, latest DATETIME)`)
	for i := 0; i < 12; i++ {
		querytest.MustExec(t, db, fmt.Sprintf(`INSERT INTO svc VALUES ('svc-%02d', %d, '2026-11-21 09:%02d:00')`, i, 100-i, i))
	}
	querytest.MustExec(t, db, `INSERT INTO svc VALUES ('', 1, '2026-11-21 08:00:00')`)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{
		logSummaryAggQuery:  `SELECT total, errors, warns, infos, debugs, latest_at FROM agg`,
		logTopServicesQuery: `SELECT name, cnt, latest FROM svc ORDER BY cnt DESC`,
		logNamespacesQuery:  `SELECT 'shop', 320 WHERE 0`,
		serviceErrorsQuery:  `SELECT 'checkout', 'shop', '', 42 WHERE 0`,
	}}
	summary, err := NewLogQueryRepository(client).GetSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.TopServices) != log.MaxTopServices || summary.TopServices[0].Service != "svc-00" {
		t.Errorf("TopServices 仍是前 10 个：%+v", summary.TopServices)
	}
	if len(summary.ServiceLatest) != 12 {
		t.Fatalf("各服务的最新时刻（12 个有名字的）：%+v", summary.ServiceLatest)
	}
	want := log.ServiceLatest{Service: "svc-11", LatestAt: time.Date(2026, 11, 21, 9, 11, 0, 0, time.UTC)}
	if !reflect.DeepEqual(summary.ServiceLatest[11], want) {
		t.Errorf("第 12 个：%+v，want %+v", summary.ServiceLatest[11], want)
	}
}

// 这条查询带时间范围与条数上限
func TestLogTopServicesQuery_BoundedByWindowAndLimit(t *testing.T) {
	if !strings.Contains(logTopServicesQuery, logSummaryWindow) {
		t.Error("要带日志概要的时间窗")
	}
	if !strings.Contains(logTopServicesQuery, "LIMIT "+strconv.Itoa(log.MaxLogServices)) || log.MaxLogServices <= 0 || log.MaxLogServices > 1000 {
		t.Errorf("要带条数上限：%s", logTopServicesQuery)
	}
	if !strings.Contains(logTopServicesQuery, "max(Timestamp)") {
		t.Error("取各服务最新一条的时间")
	}
}
