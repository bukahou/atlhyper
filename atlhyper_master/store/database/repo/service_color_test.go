package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestServiceColorRepo(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	media := database.ServiceColor{ClusterID: "c1", App: "shop", Service: "shop-media", Color: 2, LastSeen: t0}
	if err := db.ServiceColors.Upsert(ctx, []database.ServiceColor{media, {ClusterID: "c2", App: "shop", Service: "shop-media", LastSeen: t0}}); err != nil {
		t.Fatal(err)
	}
	media.LastSeen = t0.Add(24 * time.Hour)
	if err := db.ServiceColors.Upsert(ctx, []database.ServiceColor{media}); err != nil {
		t.Fatal(err)
	}
	if err := db.ServiceColors.Delete(ctx, []database.ServiceColor{{ClusterID: "c2", App: "shop", Service: "shop-media"}}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ServiceColors.List(ctx)
	if err != nil || len(got) != 1 || got[0] != media {
		t.Errorf("读回 %+v %v，want 只剩 %+v", got, err, media)
	}
}
