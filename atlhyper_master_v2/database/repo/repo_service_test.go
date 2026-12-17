package repo_test

import (
	"context"
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
)

// 一个仓库对应的服务整组替换：新的一组生效，旧的不留；别的仓库不受影响
func TestRepoServices_ReplaceIsPerRepo(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.RepoServices.Replace(ctx, "example-org/shop", []database.RepoService{{Namespace: "shop", Service: "checkout"}, {Namespace: "shop", Service: "catalog"}}))
	must(db.RepoServices.Replace(ctx, "example-org/platform", []database.RepoService{{Namespace: "platform", Service: "gateway"}}))
	must(db.RepoServices.Replace(ctx, "example-org/shop", []database.RepoService{{Namespace: "shop", Service: "search"}}))

	got, err := db.RepoServices.List(ctx)
	must(err)
	want := []database.RepoService{
		{Repo: "example-org/platform", Namespace: "platform", Service: "gateway"},
		{Repo: "example-org/shop", Namespace: "shop", Service: "search"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	// 换成空的一组 = 清掉这个仓库的对应
	must(db.RepoServices.Replace(ctx, "example-org/shop", nil))
	got, err = db.RepoServices.List(ctx)
	must(err)
	if len(got) != 1 || got[0].Repo != "example-org/platform" {
		t.Errorf("清空后 got %+v", got)
	}
}

// 同一组里重复的服务只记一次（主键约束），整组写入失败时旧的一组原样保留（先删后插在同一个事务里）
func TestRepoServices_ReplaceIsAtomic(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.RepoServices.Replace(ctx, "example-org/shop", []database.RepoService{{Namespace: "shop", Service: "checkout"}}); err != nil {
		t.Fatal(err)
	}
	dup := []database.RepoService{{Namespace: "shop", Service: "catalog"}, {Namespace: "shop", Service: "catalog"}}
	if err := db.RepoServices.Replace(ctx, "example-org/shop", dup); err == nil {
		t.Fatal("重复的服务应当写入失败")
	}
	got, _ := db.RepoServices.List(ctx)
	if len(got) != 1 || got[0].Service != "checkout" {
		t.Errorf("写入失败后应保留旧的一组，got %+v", got)
	}
}

// 登记可带环境：同一个仓库同一个服务按环境登记几次各一行，读回环境原样（nil = 各环境都算、空串 = 只对没报环境的）
func TestRepoServices_Env(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	dev, none := "dev", ""
	in := []database.RepoService{{Namespace: "shop", Service: "checkout", Env: &dev}, {Namespace: "shop", Service: "checkout"}, {Namespace: "shop", Service: "checkout", Env: &none}}
	if err := db.RepoServices.Replace(ctx, "example-org/shop", in); err != nil {
		t.Fatal(err)
	}
	got, err := db.RepoServices.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []database.RepoService{
		{Repo: "example-org/shop", Namespace: "shop", Service: "checkout"},
		{Repo: "example-org/shop", Namespace: "shop", Service: "checkout", Env: &none},
		{Repo: "example-org/shop", Namespace: "shop", Service: "checkout", Env: &dev},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
