package query

import (
	"context"
	"testing"
	"time"
)

// 最近几次带上回应头：记下了的（含回应里没有 Server 头的空串）HeadersKnown = true；
// 改版前写的数据（没有这两项属性）HeadersKnown = false，两项为空
func TestProbeLatest_ResponseHeaders(t *testing.T) {
	db := sqliteDB(t)
	mustExec(t, db, `CREATE TABLE attempts(host TEXT, at DATETIME, path TEXT, code TEXT, err TEXT, server TEXT, ct TEXT, known INTEGER)`)
	mustExec(t, db, `INSERT INTO attempts VALUES
		('shop.example.com', '2026-12-01 00:01:00', '/x', '404', '', 'gw-a', 'text/plain', 1),
		('shop.example.com', '2026-12-01 00:00:30', '/x', '200', '', '', 'application/json', 1),
		('shop.example.com', '2026-12-01 00:00:00', '/x', '503', '', '', '', 0)`)
	mustExec(t, db, `CREATE TABLE empty(a TEXT)`)
	where, _ := probeWhere(ProbeMetricStatus, "c1", time.Hour)
	phWhere, _ := probeWhere(ProbeMetricDuration, "c1", time.Hour)
	certWhere, _ := probeWhere(ProbeMetricCertLeft, "c1", probeCertLookback)
	client := &cannedClient{db: db, canned: map[string]string{
		buildProbeAttemptsQuery(where, 3): `SELECT host, at, path, code, err, server, ct, known FROM attempts ORDER BY at DESC`,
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
	if !a[0].HeadersKnown || a[0].StatusCode != 404 || a[0].Server != "gw-a" || a[0].ContentType != "text/plain" {
		t.Errorf("网关回的 404：%+v", a[0])
	}
	if !a[1].HeadersKnown || a[1].Server != "" || a[1].ContentType != "application/json" {
		t.Errorf("应用回的 200（没有 Server 头）：%+v", a[1])
	}
	if a[2].HeadersKnown || a[2].Server != "" || a[2].ContentType != "" {
		t.Errorf("改版前写的：%+v", a[2])
	}
}
