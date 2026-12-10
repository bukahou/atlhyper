package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/log"
)

// 起止时间写错时报错：不能变成「不加时间条件」的全表扫描
func TestLogBuildWhere_InvalidAbsoluteRangeIsAnError(t *testing.T) {
	r := &logRepository{}
	_, _, err := r.buildWhere(300, repository.LogQueryOptions{StartTime: "yesterday", EndTime: "2026-11-19T00:00:00Z"})
	if err == nil {
		t.Fatal("起止时间解析失败应返回错误")
	}
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{StartTime: "2026-11-18T00:00:00Z", EndTime: "2026-11-19T00:00:00Z"})
	if err != nil || !strings.Contains(where, "Timestamp >= ?") || !strings.Contains(where, "Timestamp <= ?") || len(args) != 2 {
		t.Fatalf("合法起止时间：where=%q args=%v err=%v", where, args, err)
	}
}

// 相对时间有上限（执行方自己守门，不只靠 Master）
func TestSinceSeconds_Capped(t *testing.T) {
	if got := sinceSeconds(365 * 24 * time.Hour); got != int64(maxQueryWindow.Seconds()) {
		t.Errorf("一年 → %d 秒，want 上限 %d", got, int64(maxQueryWindow.Seconds()))
	}
	if got := sinceSeconds(0); got != 300 {
		t.Errorf("没给 → %d，want 默认 300", got)
	}
}

// 按命名空间过滤：与概要里按命名空间计数的取法一致（service.namespace，其次 k8s.namespace.name），参数化
func TestBuildWhere_Namespace(t *testing.T) {
	r := &logRepository{}
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{Namespace: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, serviceNamespaceExpr("")+" = ?") || len(args) != 1 || args[0] != "shop" {
		t.Errorf("where=%s args=%v", where, args)
	}
}

// 测试工具名单的命名空间：同一取法 NOT IN，参数化；不给时没有这个条件（阳性对照）
func TestBuildWhere_ExcludeNamespaces(t *testing.T) {
	r := &logRepository{}
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{ExcludeNamespaces: []string{"example-testing", "example-tools"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, serviceNamespaceExpr("")+" NOT IN (?, ?)") || !slices.Equal(args[len(args)-2:], []any{"example-testing", "example-tools"}) {
		t.Errorf("where=%s args=%v", where, args)
	}
	plain, _, _ := r.buildWhere(300, repository.LogQueryOptions{})
	if strings.Contains(plain, "NOT IN") {
		t.Errorf("没给名单不应排除：%s", plain)
	}
}

// 选「错误」：ERROR、SEVERE、FATAL、CRITICAL 都算（与计数同一张表），参数化
func TestBuildWhere_LevelExpandsToClass(t *testing.T) {
	r := &logRepository{}
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{Level: "ERROR"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "SeverityText IN (?, ?, ?, ?)") || len(args) < 4 ||
		!slices.Equal(args[len(args)-4:], []any{"ERROR", "SEVERE", "FATAL", "CRITICAL"}) {
		t.Errorf("where=%q args=%v", where, args)
	}
}

// 日志页左侧「服务」「命名空间」的分布与柱图同一个 WHERE（时间窗与筛选条件），各带上限
func TestHistogramFacetsQueries_SameWhereAsHistogram(t *testing.T) {
	r := &logRepository{}
	where, _, err := r.buildWhere(7*24*3600, repository.LogQueryOptions{Service: "api", Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	svc, ns := histogramFacetsQueries(where)
	for name, q := range map[string]string{"服务": svc, "命名空间": ns} {
		if !strings.Contains(q, where) || !strings.Contains(q, "Timestamp >= now() - INTERVAL 604800 SECOND") || !strings.Contains(q, "ServiceName = ?") || !strings.Contains(q, "LIMIT ") {
			t.Errorf("%s的分布要带柱图的条件与上限：\n%s", name, q)
		}
	}
	if !strings.Contains(ns, serviceNamespaceExpr("")) {
		t.Errorf("命名空间与 APM 服务同一取法：\n%s", ns)
	}
}

// 选「其他」：不属于错误 / 警告 / 信息三类的 severity（含空串），与计数的归类同一张表
func TestBuildWhere_LevelOtherExcludesClasses(t *testing.T) {
	r := &logRepository{}
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{Level: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "SeverityText NOT IN (") || len(args) != len(log.ClassifiedSeverities()) {
		t.Errorf("where=%q args=%v", where, args)
	}
}
