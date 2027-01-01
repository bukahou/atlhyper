package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 镜像标注：同一个（摘要，平台）整行替换；不同平台各一行
func TestCodeLocate_ImageMeta(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	failed := database.ImageMeta{Digest: "sha256:aa", Platform: "linux/arm64", Repository: "ghcr.io/example-org/checkout", Status: "failed", Attempts: 1, FetchedAt: at}
	if err := db.CodeLocate.UpsertImageMeta(ctx, failed); err != nil {
		t.Fatal(err)
	}
	ok := failed
	ok.Status, ok.Attempts, ok.Source, ok.Revision, ok.SourceFrom, ok.RevisionFrom, ok.FetchedAt = "ok", 0,
		"https://github.com/example-org/example-repo", "0123456", "index_annotation", "config_label", at.Add(time.Minute)
	if err := db.CodeLocate.UpsertImageMeta(ctx, ok); err != nil {
		t.Fatal(err)
	}
	amd := database.ImageMeta{Digest: "sha256:aa", Platform: "linux/amd64", Repository: "ghcr.io/example-org/checkout", Status: "no_annotation", FetchedAt: at}
	if err := db.CodeLocate.UpsertImageMeta(ctx, amd); err != nil {
		t.Fatal(err)
	}
	rows, err := db.CodeLocate.ListImageMeta(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("两个平台两行：%+v %v", rows, err)
	}
	for _, r := range rows {
		if r.Platform == "linux/arm64" && (r != ok) {
			t.Errorf("整行替换：%+v", r)
		}
	}
}

// 版本历史：同一个摘要只有一行，再写只把最后看到的时刻往后推（第一次看到的不变、往前的时刻不回退）；换了摘要新起一行；
// 按工作负载列出（最后看到的在前）；保留期之前的删掉
func TestCodeLocate_WorkloadRevisions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	row := func(digest string, first, last time.Time) database.WorkloadRevision {
		return database.WorkloadRevision{ClusterID: "cluster-a", K8sNamespace: "shop", Kind: "Deployment", Workload: "checkout", Container: "app",
			Digest: digest, ImageRef: "ghcr.io/example-org/checkout:dev-" + digest[7:], FirstSeen: first, LastSeen: last}
	}
	if err := db.CodeLocate.UpsertWorkloadRevisions(ctx, []database.WorkloadRevision{row("sha256:1111111", t0, t0)}); err != nil {
		t.Fatal(err)
	}
	// 主控重启后内存里的第一次看到是重启时刻：库里的不被它改
	if err := db.CodeLocate.UpsertWorkloadRevisions(ctx, []database.WorkloadRevision{row("sha256:1111111", t0.Add(time.Hour), t0.Add(2*time.Hour))}); err != nil {
		t.Fatal(err)
	}
	// 晚到的旧时刻不回退
	if err := db.CodeLocate.UpsertWorkloadRevisions(ctx, []database.WorkloadRevision{row("sha256:1111111", t0, t0.Add(time.Hour))}); err != nil {
		t.Fatal(err)
	}
	if err := db.CodeLocate.UpsertWorkloadRevisions(ctx, []database.WorkloadRevision{row("sha256:2222222", t0.Add(3*time.Hour), t0.Add(4*time.Hour))}); err != nil {
		t.Fatal(err)
	}
	got, err := db.CodeLocate.ListWorkloadRevisions(ctx, "cluster-a", "shop", "Deployment", "checkout", 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("两个摘要两行：%+v %v", got, err)
	}
	if got[0].Digest != "sha256:2222222" || !got[1].FirstSeen.Equal(t0) || !got[1].LastSeen.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("最后看到的在前；同一摘要第一次看到不变、最后看到只往后：%+v", got)
	}
	if other, _ := db.CodeLocate.ListWorkloadRevisions(ctx, "cluster-a", "shop-dev", "Deployment", "checkout", 10); len(other) != 0 {
		t.Errorf("别的 K8s 命名空间里的同名工作负载不算：%+v", other)
	}
	n, err := db.CodeLocate.DeleteWorkloadRevisionsSeenBefore(ctx, t0.Add(3*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("保留期之前的删掉 1 行：%d %v", n, err)
	}
	if left, _ := db.CodeLocate.ListWorkloadRevisions(ctx, "cluster-a", "shop", "Deployment", "checkout", 10); len(left) != 1 || left[0].Digest != "sha256:2222222" {
		t.Errorf("留下新的那行：%+v", left)
	}
}

// 登记：同一个（服务，环境）再写是替换（第一次登记的时刻不变）；NULL（各环境都算）与空串（只对没报环境的）是两条；按环境删
func TestCodeRegistrations(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	empty := ""
	rows := []database.CodeRegistration{
		{Namespace: "shop", Service: "checkout", Repo: "example-org/a", CreatedAt: t0, UpdatedAt: t0},
		{Namespace: "shop", Service: "checkout", Env: &empty, Repo: "example-org/b", CreatedAt: t0, UpdatedAt: t0},
	}
	if err := db.CodeRegistrations.Upsert(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if err := db.CodeRegistrations.Upsert(ctx, []database.CodeRegistration{{Namespace: "shop", Service: "checkout", Repo: "example-org/c", Subdir: "svc/checkout",
		CreatedAt: t0.Add(time.Hour), UpdatedAt: t0.Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	got, err := db.CodeRegistrations.List(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("两条：%+v %v", got, err)
	}
	if got[0].Env != nil || got[0].Repo != "example-org/c" || got[0].Subdir != "svc/checkout" || !got[0].CreatedAt.Equal(t0) || !got[0].UpdatedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("各环境都算的在前、替换后第一次登记的时刻不变：%+v", got[0])
	}
	if got[1].Env == nil || *got[1].Env != "" || got[1].Repo != "example-org/b" {
		t.Errorf("空串环境那条不动：%+v", got[1])
	}
	if ok, err := db.CodeRegistrations.Delete(ctx, "shop", "checkout", nil); err != nil || !ok {
		t.Fatalf("删各环境都算的：%v %v", ok, err)
	}
	if ok, _ := db.CodeRegistrations.Delete(ctx, "shop", "checkout", nil); ok {
		t.Error("再删一次：没有")
	}
	if left, _ := db.CodeRegistrations.List(ctx); len(left) != 1 || left[0].Env == nil {
		t.Errorf("留下空串那条：%+v", left)
	}
}
