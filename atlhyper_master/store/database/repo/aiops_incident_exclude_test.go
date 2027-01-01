package repo_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 主体命名空间在排除名单里的事件：列表与总数都不算（先排除再分页，总数不随 limit 变）；
// 只认「命名空间/类型/名字」的第一段、区分大小写，名字里含这个词的不算；名单为空时照旧（阳性对照）
func TestIncidentList_ExcludeSubjectNamespaces(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for i, subject := range []string{
		"shop/deployment/web",       // 留
		"tools-x/deployment/runner", // 去掉
		"shop/deployment/checkout",  // 留
		"tools-x/pod/runner-1",      // 去掉
		"Tools-X/deployment/upper",  // 留：大小写不同
		"_cluster/node/tools-x",     // 留：名字里含这个词
		"tools-xy/deployment/other", // 留：前缀相同但不是同一个命名空间
	} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-" + string(rune('a'+i)), ClusterID: "c1", State: "incident", Severity: "high",
			Subject: subject, StartedAt: t0.Add(time.Duration(i) * time.Minute), CreatedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(limit int, exclude []string) ([]string, int) {
		opts := database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: limit, ExcludeSubjectNamespaces: exclude}
		rows, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		n, err := db.AIOpsIncident.Count(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		var subjects []string
		for _, r := range rows {
			subjects = append(subjects, r.Subject)
		}
		slices.Sort(subjects)
		return subjects, n
	}
	for _, limit := range []int{100, 3, 1} {
		got, n := list(limit, []string{"tools-x"})
		if n != 5 {
			t.Errorf("limit %d：总数 = %d，要 5（去掉 2 起，不随 limit 变）", limit, n)
		}
		if len(got) != min(limit, 5) || slices.ContainsFunc(got, func(s string) bool { return s == "tools-x/deployment/runner" || s == "tools-x/pod/runner-1" }) {
			t.Errorf("limit %d：列表 = %v", limit, got)
		}
	}
	if _, n := list(100, nil); n != 7 {
		t.Errorf("名单为空时一起不去：%d", n)
	}
}
