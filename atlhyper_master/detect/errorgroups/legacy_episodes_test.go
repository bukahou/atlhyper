package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 详情「以前出现过的几回」：还没按新指纹记进库的一种读旧指纹那一行的各回（与列表上的状态同一行）；
// 已按新指纹记进库的只读新的（回合不并：上线后的那一回从新指纹起算）
func TestDetail_EpisodesFromLegacyRowUntilRecorded(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	s, r := newTestService(t, envSplitAgent(t0), t0)
	ctx := context.Background()
	legacy := seedLegacyRow(t, r, keyCartNoEnv, t0.Add(-48*time.Hour), "")
	for _, start := range []time.Time{t0.Add(-48 * time.Hour), t0.Add(-20 * time.Hour)} {
		if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: legacy, StartedAt: start, EndedAt: start.Add(time.Hour), Count: 4}); err != nil {
			t.Fatal(err)
		}
	}
	fp := Fingerprint(keyCartNoEnv)
	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: t0.Add(-time.Hour), To: t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Episodes) != 2 || d.Episodes[0].StartedAt != stamp(t0.Add(-20*time.Hour)) {
		t.Fatalf("还没记进库：读旧指纹那一行的各回：%+v", d.Episodes)
	}

	// 记进库之后（上线后又出现）：只读新指纹的各回
	if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: fp, StartedAt: t0.Add(-10 * time.Minute), Count: 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkKnown(ctx, "c1", fp, "bob"); err != nil { // 按新指纹记进库
		t.Fatal(err)
	}
	d, err = s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: t0.Add(-time.Hour), To: t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Episodes) != 1 || d.Episodes[0].StartedAt != stamp(t0.Add(-10*time.Minute)) {
		t.Errorf("记进库之后只读新指纹的：%+v", d.Episodes)
	}
}
