package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestEntryComponents_CreateListDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	add := func(cluster, ns, kind, name string) (int64, error) {
		return db.EntryComponents.Create(ctx, &database.EntryComponent{
			ClusterID: cluster, Namespace: ns, Kind: kind, Name: name, Note: "公网流量先经过它", CreatedBy: "alice", CreatedAt: at,
		}, 3)
	}
	list, err := db.EntryComponents.List(ctx, "c1")
	if err != nil || len(list) != 0 {
		t.Fatalf("空清单：%v %v", list, err)
	}
	id1, err := add("c1", "edge", "Deployment", "tunnel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := add("c1", "edge", "Deployment", "tunnel"); !errors.Is(err, database.ErrEntryComponentExists) {
		t.Errorf("同一项再加一次：%v，want ErrEntryComponentExists", err)
	}
	if _, err := add("c2", "edge", "Deployment", "tunnel"); err != nil {
		t.Errorf("别的集群可以有同一项：%v", err)
	}
	if _, err := add("c1", "kube-system", "DaemonSet", "proxy"); err != nil {
		t.Fatal(err)
	}
	if _, err := add("c1", "edge", "Deployment", "relay"); err != nil {
		t.Fatal(err)
	}
	if _, err := add("c1", "edge", "StatefulSet", "lb"); !errors.Is(err, database.ErrEntryComponentLimit) {
		t.Errorf("满 3 项再加：%v，want ErrEntryComponentLimit", err)
	}
	list, err = db.EntryComponents.List(ctx, "c1")
	if err != nil || len(list) != 3 {
		t.Fatalf("c1 应有 3 项：%d %v", len(list), err)
	}
	if list[0].Name != "relay" || list[1].Name != "tunnel" || list[2].Namespace != "kube-system" {
		t.Errorf("按命名空间、种类、名字排：%+v %+v %+v", list[0], list[1], list[2])
	}
	if list[1].ID != id1 || list[1].Note != "公网流量先经过它" || list[1].CreatedBy != "alice" || !list[1].CreatedAt.Equal(at) {
		t.Errorf("字段原样取回：%+v", list[1])
	}
	if ok, err := db.EntryComponents.Delete(ctx, "c2", id1); ok || err != nil {
		t.Errorf("按别的集群删不掉这一项：%v %v", ok, err)
	}
	if ok, err := db.EntryComponents.Delete(ctx, "c1", id1); !ok || err != nil {
		t.Errorf("删掉：%v %v", ok, err)
	}
	if ok, _ := db.EntryComponents.Delete(ctx, "c1", id1); ok {
		t.Error("删过的再删应为 false")
	}
	if list, _ := db.EntryComponents.List(ctx, "c1"); len(list) != 2 {
		t.Errorf("删掉一项后剩 2 项：%d", len(list))
	}
	if list, _ := db.EntryComponents.List(ctx, "c2"); len(list) != 1 {
		t.Errorf("别的集群不受影响：%d", len(list))
	}
}
