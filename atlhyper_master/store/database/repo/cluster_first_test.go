package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
)

func firstCluster(id, tokenHash string) *database.Cluster {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &database.Cluster{ClusterID: id, Name: id, TokenHash: tokenHash, TokenPrefix: "atlk_abc", TokenIssuedAt: &at}
}

func registerFirst(t *testing.T, db *database.DB, cluster *database.Cluster) repo.FirstClusterOutcome {
	t.Helper()
	outcome, err := repo.RegisterFirstCluster(context.Background(), db, sqlite.NewDialect(), cluster)
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

// 登记表是空的：登记一行，令牌的哈希、前缀、签发时刻一起写进去；再来一次不重复登记
func TestRegisterFirstCluster_EmptyThenAgain(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()

	if got := registerFirst(t, db, firstCluster("shop", "hash-1")); got != repo.FirstClusterRegistered {
		t.Fatalf("空表应当登记，实际 %v", got)
	}
	found, err := db.Cluster.GetByTokenHash(ctx, "hash-1")
	if err != nil || found == nil || found.ClusterID != "shop" || found.Name != "shop" || found.TokenPrefix != "atlk_abc" || found.TokenIssuedAt == nil {
		t.Fatalf("按令牌应查得到刚登记的集群：%+v %v", found, err)
	}

	if got := registerFirst(t, db, firstCluster("shop", "hash-2")); got != repo.FirstClusterExists {
		t.Errorf("已有登记应当不动，实际 %v", got)
	}
	if found, _ := db.Cluster.GetByTokenHash(ctx, "hash-1"); found == nil {
		t.Error("原来的令牌应当照旧有效")
	}
}

// 登记表里已有别的集群（不是首次启动）：什么都不改
func TestRegisterFirstCluster_ExistingRegistryUntouched(t *testing.T) {
	db := openTestDB(t)
	registerCluster(t, db, "prod", "生产")

	if got := registerFirst(t, db, firstCluster("shop", "hash-1")); got != repo.FirstClusterExists {
		t.Fatalf("已有登记应当不动，实际 %v", got)
	}
	clusters, err := db.Cluster.List(context.Background())
	if err != nil || len(clusters) != 1 || clusters[0].ClusterID != "prod" || clusters[0].TokenHash != "" {
		t.Errorf("登记表应当没变：%+v %v", clusters, err)
	}
}

// 首次登记做过之后登记被人删掉：下次启动不再登记，否则删除登记时作废的令牌（可能正因为泄漏才删）又能用了
func TestRegisterFirstCluster_NotRepeatedAfterUnregister(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	registerFirst(t, db, firstCluster("shop", "hash-1"))
	if err := db.Cluster.Delete(ctx, "shop"); err != nil {
		t.Fatal(err)
	}

	if got := registerFirst(t, db, firstCluster("shop", "hash-1")); got != repo.FirstClusterDoneBefore {
		t.Fatalf("删掉登记后不该再登记，实际 %v", got)
	}
	if found, _ := db.Cluster.GetByTokenHash(ctx, "hash-1"); found != nil {
		t.Error("删掉登记后令牌应当仍然作废")
	}
}

// 起来时已经有登记（人先在页面上登记过，或还原了旧库）、之后被删掉：安装包给的令牌同样不能因为重启又登记上
func TestRegisterFirstCluster_NotRegisteredAfterExistingRemoved(t *testing.T) {
	for name, id := range map[string]string{"登记的就是这个集群": "shop", "登记的是别的集群": "prod"} {
		t.Run(name, func(t *testing.T) {
			db, ctx := openTestDB(t), context.Background()
			registerCluster(t, db, id, id)
			if got := registerFirst(t, db, firstCluster("shop", "hash-1")); got != repo.FirstClusterExists {
				t.Fatalf("已有登记应当不动，实际 %v", got)
			}
			if err := db.Cluster.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			if got := registerFirst(t, db, firstCluster("shop", "hash-1")); got != repo.FirstClusterDoneBefore {
				t.Errorf("人删掉登记之后不该自动登记，实际 %v", got)
			}
			if found, _ := db.Cluster.GetByTokenHash(ctx, "hash-1"); found != nil {
				t.Error("令牌不该因为重启又能用")
			}
		})
	}
}
