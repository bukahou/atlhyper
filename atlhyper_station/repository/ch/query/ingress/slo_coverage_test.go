package ingress

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
)

// 计数查询交回增量为 0 的行（有样本、请求数没增加的后端靠它认出来）；按时间的分布仍只要有增量的格
func TestIngressCountQuery_KeepsZeroDeltaRows(t *testing.T) {
	if q := buildIngressCountQuery("AND 1"); strings.Contains(q, "HAVING") {
		t.Errorf("计数查询不该滤掉增量为 0 的行：\n%s", q)
	}
	if q := buildIngressHistoryQuery("AND 1", 60); !strings.Contains(q, "HAVING requests > 0") {
		t.Errorf("按时间的分布照旧只要有增量的格：\n%s", q)
	}
}

// 有样本、请求数没增加的后端进 IdleBackends，不进 Current；有请求的后端照旧；缺服务标签的行哪里都不算
func TestListIngressSLO_IdleBackendsSeparated(t *testing.T) {
	db := querytest.SqliteDB(t)
	count := buildIngressCountQuery("AND TimeUnix >= now() - INTERVAL 3600 SECOND")
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{count: `
		SELECT 'shop' AS ns, 'gateway' AS svc, '2' AS class, 800.0 AS delta
		UNION ALL SELECT 'shop', 'checkout', '2', 0.0
		UNION ALL SELECT 'shop', 'checkout', '5', 0.0
		UNION ALL SELECT 'other', 'web', '2', 0.0
		UNION ALL SELECT 'other', 'web', '5', 3.0
		UNION ALL SELECT '', '', '2', 7.0`}}
	repo := &sloRepository{client: client}
	items, cov, err := repo.ListIngressSLO(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, it := range items {
		keys = append(keys, it.ServiceKey)
		if it.TotalRequests == 0 {
			t.Errorf("Current 只列有请求的后端：%+v", it)
		}
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"other/web", "shop/gateway"}) {
		t.Errorf("有请求的后端：%v", keys)
	}
	if cov == nil || !slices.Equal(cov.IdleBackends, []string{"shop/checkout"}) {
		t.Fatalf("有样本、请求数没增加的后端：%+v", cov)
	}
}

// 阳性对照：都有请求时 IdleBackends 为空（不是 nil：新版 Agent 带了这一项，主控据此知道没出现的后端是没采到）
func TestListIngressSLO_NoIdleWhenAllServed(t *testing.T) {
	db := querytest.SqliteDB(t)
	count := buildIngressCountQuery("AND TimeUnix >= now() - INTERVAL 3600 SECOND")
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{count: `
		SELECT 'shop' AS ns, 'gateway' AS svc, '2' AS class, 800.0 AS delta
		UNION ALL SELECT 'shop', 'checkout', '5', 2.0`}}
	items, cov, err := (&sloRepository{client: client}).ListIngressSLO(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || cov == nil || cov.IdleBackends == nil || len(cov.IdleBackends) != 0 {
		t.Fatalf("items %d，coverage %+v", len(items), cov)
	}
}

// 样本的起止跟着交回：主控据此知道数据满不满窗口；没有样本时不给（不拿 1970 年当起点）
func TestListIngressSLO_SampleSpan(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE span(a DATETIME, b DATETIME, n INTEGER)`)
	querytest.MustExec(t, db, `INSERT INTO span VALUES ('2026-12-01 00:00:00', '2026-12-01 00:10:00', 40)`)
	filter := "AND TimeUnix >= now() - INTERVAL 3600 SECOND"
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{
		buildIngressCountQuery(filter): `SELECT 'shop' AS ns, 'checkout' AS svc, '2' AS class, 8.0 AS delta`,
		buildIngressSpanQuery(filter):  `SELECT a, b, n FROM span`,
	}}
	_, cov, err := (&sloRepository{client: client}).ListIngressSLO(context.Background(), time.Hour)
	if err != nil || cov.FirstAt == nil || cov.LastAt == nil || cov.LastAt.Sub(*cov.FirstAt) != 10*time.Minute {
		t.Fatalf("起止：%+v %v", cov, err)
	}
	querytest.MustExec(t, db, `UPDATE span SET a = '1970-01-01 00:00:00', b = '1970-01-01 00:00:00', n = 0`)
	if _, cov, err = (&sloRepository{client: client}).ListIngressSLO(context.Background(), time.Hour); err != nil || cov.FirstAt != nil || cov.LastAt != nil {
		t.Fatalf("没有样本：%+v %v", cov, err)
	}
}
