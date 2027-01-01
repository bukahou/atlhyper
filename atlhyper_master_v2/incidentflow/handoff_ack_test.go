package incidentflow

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 转交只是指派：处理人是对方、但在等对方接手；对方点「我来处理」才算接手，那一刻记进时间线（接手一条）
func TestHandoff_AwaitsUntilTargetClaims(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice, bob := userID(t, db, "alice"), userID(t, db, "bob")
	at := time.Date(2026, 12, 1, 5, 1, 0, 0, time.UTC)
	if _, err := s.Claim(ctx, "inc-live", alice, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	o, err := s.Handoff(ctx, "inc-live", alice, bob, "", seenNow(t, db, "inc-live"))
	if err != nil || !o.Awaiting || o.Name != "bob" {
		t.Fatalf("转交后是等待接手：%+v %v", o, err)
	}
	row, _ := db.IncidentOwners.Get(ctx, "inc-live")
	if row == nil || !row.Awaiting || row.UserID != bob {
		t.Fatalf("库里记着指派给 bob、等待接手：%+v", row)
	}
	accepted := at.Add(10 * time.Minute)
	s.now = func() time.Time { return accepted }
	if o, err = s.Claim(ctx, "inc-live", bob, seenNow(t, db, "inc-live")); err != nil || o.Awaiting {
		t.Fatalf("对方点了我来处理：%+v %v", o, err)
	}
	if row, _ = db.IncidentOwners.Get(ctx, "inc-live"); row.Awaiting || !row.ClaimedAt.Equal(accepted) {
		t.Errorf("接手后不再等待、时刻是接手那一刻：%+v", row)
	}
	items := timelineItems(t, db, "inc-live")
	if len(items) != 3 || items[0].Kind != aiops.TimelineItemClaimed || items[1].Kind != aiops.TimelineItemHandedOff ||
		items[2].Kind != aiops.TimelineItemAccepted || items[2].Actor != "bob" || !items[2].At.Equal(accepted) {
		t.Errorf("时间线：认领、转交、接手：%+v", items)
	}
}

// 对照：转交后别人（不是被指派的人）点「我来处理」是认领，不是接手
func TestHandoff_OtherClaimIsNotAccept(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice, bob := userID(t, db, "alice"), userID(t, db, "bob")
	if _, err := s.Handoff(ctx, "inc-live", alice, bob, "", seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if o, err := s.Claim(ctx, "inc-live", alice, seenNow(t, db, "inc-live")); err != nil || o.Awaiting || o.Name != "Alice" {
		t.Fatalf("alice 自己接过来：%+v %v", o, err)
	}
	items := timelineItems(t, db, "inc-live")
	if len(items) != 2 || items[1].Kind != aiops.TimelineItemClaimed {
		t.Errorf("别人点的是认领：%+v", items)
	}
}

func timelineItems(t *testing.T, db *database.DB, id string) []aiops.IncidentTimelineItem {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	tl := []*aiops.IncidentTimeline{}
	for _, r := range rows {
		tl = append(tl, &aiops.IncidentTimeline{Timestamp: r.Timestamp, EventType: r.EventType, Detail: r.Detail})
	}
	return incident.BuildTimelineView(tl)
}
