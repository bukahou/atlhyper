package probe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/probe"
)

// 最近几次带上回应头：记下了的（含回应里没有 Server 头的空串）HeadersKnown = true；
// 改版前写的数据（没有这两项属性）HeadersKnown = false，两项为空
func TestProbeLatest_ResponseHeaders(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE attempts(host TEXT, at DATETIME, path TEXT, code TEXT, err TEXT, server TEXT, ct TEXT, known INTEGER, scheme TEXT)`)
	querytest.MustExec(t, db, `INSERT INTO attempts VALUES
		('shop.example.com', '2026-12-01 00:01:00', '/x', '404', '', 'gw-a', 'text/plain', 1, 'http'),
		('shop.example.com', '2026-12-01 00:00:30', '/x', '200', '', '', 'application/json', 1, 'https'),
		('shop.example.com', '2026-12-01 00:00:00', '/x', '503', '', '', '', 0, '')`)
	querytest.MustExec(t, db, `CREATE TABLE empty(a TEXT)`)
	where, _ := probeWhere(metricnames.ProbeMetricStatus, "c1", time.Hour)
	phWhere, _ := probeWhere(metricnames.ProbeMetricDuration, "c1", time.Hour)
	certWhere, _ := probeWhere(metricnames.ProbeMetricCertLeft, "c1", probeCertLookback)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{
		buildProbeAttemptsQuery(where, 3): `SELECT host, at, path, code, err, server, ct, known, scheme FROM attempts ORDER BY at DESC`,
		buildProbePhasesQuery(phWhere):    `SELECT a, a, a, a FROM empty`,
		buildProbeCertQuery(certWhere):    `SELECT a, a, a FROM empty`,
	}}
	got, err := (&probeRepository{client: client}).Latest(context.Background(), "c1", time.Hour, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Attempts) != 3 {
		t.Fatalf("一个域名三次：%+v", got)
	}
	a := got[0].Attempts
	if !a[0].HeadersKnown || a[0].StatusCode != 404 || a[0].Server != "gw-a" || a[0].ContentType != "text/plain" || a[0].Scheme != probe.SchemeHTTP {
		t.Errorf("网关回的 404：%+v", a[0])
	}
	if !a[1].HeadersKnown || a[1].Server != "" || a[1].ContentType != "application/json" {
		t.Errorf("应用回的 200（没有 Server 头）：%+v", a[1])
	}
	if a[2].HeadersKnown || a[2].Scheme != "" || a[2].Server != "" || a[2].ContentType != "" {
		t.Errorf("改版前写的：%+v", a[2])
	}
}

// 一段时间里最近一次没打开的：按域名与期望算打得开的类别排除（参数化，不拼进查询）、新 → 旧取一次，带回应头；没有时为空列表
func TestProbeLastFailure_NewestNotOpened(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE fails(at DATETIME, path TEXT, code TEXT, err TEXT, server TEXT, ct TEXT, known INTEGER)`)
	querytest.MustExec(t, db, `INSERT INTO fails VALUES ('2026-12-01 00:01:00', '/x', '502', '', 'gw-a', 'text/html', 1)`)
	rng := repository.ProbeRange{Since: 6 * time.Hour}
	where, _ := probeLastFailureWhere("c1", "shop.example.com", rng, "2xx_3xx")
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{
		buildProbeLastFailureQuery(where): `SELECT at, path, code, err, server, ct, known FROM fails ORDER BY at DESC LIMIT 1`,
	}}
	got, err := (&probeRepository{client: client}).LastFailure(context.Background(), "c1", "shop.example.com", rng, "2xx_3xx")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].StatusCode != 502 || got[0].Server != "gw-a" || !got[0].HeadersKnown || got[0].At != "2026-12-01T00:01:00Z" {
		t.Fatalf("最近一次没打开：%+v", got)
	}
	args := fmt.Sprint(client.Args[buildProbeLastFailureQuery(where)])
	if !strings.Contains(args, "shop.example.com 2xx 3xx]") {
		t.Errorf("按域名与期望的类别参数化：%s", args)
	}
	if !strings.Contains(where, "NOT IN (?, ?)") {
		t.Errorf("打得开的类别排除在外：%s", where)
	}

	only2xx, _ := probeLastFailureWhere("c1", "shop.example.com", rng, "2xx")
	if !strings.Contains(only2xx, "NOT IN (?)") {
		t.Errorf("只认 2xx 时 3xx 也算没打开：%s", only2xx)
	}
	querytest.MustExec(t, db, `DELETE FROM fails`)
	if none, err := (&probeRepository{client: client}).LastFailure(context.Background(), "c1", "shop.example.com", rng, "2xx_3xx"); err != nil || none == nil || len(none) != 0 {
		t.Errorf("都打开了：%+v %v", none, err)
	}
}

// 每个域名第一次打开成功：只按本集群、按打得开的类别（参数化）取最早的时刻；没有打开成功过的域名不在结果里
func TestProbeFirstOpened(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE opened(host TEXT, at DATETIME)`)
	querytest.MustExec(t, db, `INSERT INTO opened VALUES ('shop.example.com', '2026-12-01 00:01:00'), ('api.example.com', '2026-12-01 00:05:00')`)
	rng := repository.ProbeRange{Since: 8 * 24 * time.Hour}
	where, _ := probeRangeWhere(metricnames.ProbeMetricStatus, "c1", rng)
	q := buildProbeFirstOpenedQuery(where, 2)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{q: `SELECT host, at FROM opened ORDER BY host DESC`}}
	got, err := (&probeRepository{client: client}).FirstOpened(context.Background(), "c1", rng)
	if err != nil {
		t.Fatal(err)
	}
	want := []probe.FirstOpened{{Host: "api.example.com", At: "2026-12-01T00:05:00Z"}, {Host: "shop.example.com", At: "2026-12-01T00:01:00Z"}}
	if !slices.Equal(got, want) {
		t.Fatalf("按域名排好、最早的时刻：%+v", got)
	}
	if args := fmt.Sprint(client.Args[q]); !strings.HasSuffix(args, "c1 2xx 3xx]") {
		t.Errorf("集群与类别参数化：%s", args)
	}
	if !strings.Contains(q, "min(TimeUnix)") || !strings.Contains(q, "IN (?, ?)") {
		t.Errorf("取最早的一次打开成功：%s", q)
	}
}

// 用 https 收到过回应的域名：只看收到回应的、不是按 http 打的（改版前的没写方式，都是 https）
func TestProbeOpenedOverHTTPS(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE hosts(host TEXT)`)
	querytest.MustExec(t, db, `INSERT INTO hosts VALUES ('shop.example.com')`)
	where, _ := probeWhere(metricnames.ProbeMetricStatus, "c1", time.Hour)
	q := buildProbeOpenedOverHTTPSQuery(where)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{q: `SELECT host FROM hosts`}}
	got, err := (&probeRepository{client: client}).OpenedOverHTTPS(context.Background(), "c1", time.Hour)
	if err != nil || !slices.Equal(got, []string{"shop.example.com"}) {
		t.Fatalf("%v %v", got, err)
	}
	if !strings.Contains(q, "Attributes['error.type'] = ''") || !strings.Contains(q, "Attributes['url.scheme'] != 'http'") {
		t.Errorf("只算 https 收到回应的：%s", q)
	}
}
