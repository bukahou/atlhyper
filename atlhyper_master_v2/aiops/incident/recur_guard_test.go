package incident

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func recurEntry(at time.Time) *database.AIOpsIncidentTimeline {
	return &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: at, EventType: aiops.TimelineRecurrence, Detail: "复发"}
}

// 仓库边界上的复发写入：次数与状态、复发时间线每一步看影响行数，任一步不对整笔回滚；
// 已关闭的事件不被迟到的复发重开
func TestRecordRecurrence_AllOrNothing(t *testing.T) {
	ctx := context.Background()
	at := transitionEpoch.Add(40 * time.Minute)

	t.Run("对照_正常复发", func(t *testing.T) {
		s, r, _ := openSQLiteStoreWithConn(t)
		recoveredIncident(t, s)
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err != nil {
			t.Fatal(err)
		}
		if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
			t.Errorf("1 / warning / 1：%d / %s / %d", n, state, lines)
		}
	})

	t.Run("复发时间线没写上", func(t *testing.T) {
		s, r, conn := openSQLiteStoreWithConn(t)
		recoveredIncident(t, s)
		if _, err := conn.Exec(`CREATE TRIGGER ignore_recurrence BEFORE INSERT ON aiops_incident_timeline
			WHEN NEW.event_type = 'recurrence' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
			t.Fatal(err)
		}
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err == nil {
			t.Error("时间线没写上时应失败")
		}
		if n, state, lines := recurState(t, r); n != 0 || state != string(aiops.StateRecovery) || lines != 0 {
			t.Errorf("整笔回滚 0 / recovery / 0：%d / %s / %d", n, state, lines)
		}
	})

	t.Run("已关闭的不重开", func(t *testing.T) {
		s, r, _ := openSQLiteStoreWithConn(t)
		recoveredIncident(t, s)
		closedAt := transitionEpoch.Add(35 * time.Minute)
		if err := r.Resolve(ctx, "inc-1", closedAt, "recovered"); err != nil {
			t.Fatal(err)
		}
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err == nil {
			t.Error("已关闭的事件收到复发应失败")
		}
		if n, state, lines := recurState(t, r); n != 0 || state != string(aiops.StateStable) || lines != 0 {
			t.Errorf("不动 0 / stable / 0：%d / %s / %d", n, state, lines)
		}
		if inc, _ := r.GetByID(ctx, "inc-1"); inc == nil || inc.ResolvedAt == nil || !inc.ResolvedAt.Equal(closedAt) {
			t.Errorf("关闭时刻保留：%+v", inc)
		}
	})

	t.Run("同一次复发再写一次", func(t *testing.T) {
		s, r, _ := openSQLiteStoreWithConn(t)
		recoveredIncident(t, s)
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err != nil {
			t.Fatal(err)
		}
		// 同一秒内的另一个时刻也算同一次（库里的时刻是秒精度）
		err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at.Add(300*time.Millisecond)))
		if !errors.Is(err, database.ErrRecurrenceAlreadyRecorded) {
			t.Errorf("同一事件同一时刻已有复发时间线：报已写过，实际 %v", err)
		}
		if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
			t.Errorf("不再加一次 1 / warning / 1：%d / %s / %d", n, state, lines)
		}
	})

	t.Run("写过之后又关闭了", func(t *testing.T) {
		s, r, _ := openSQLiteStoreWithConn(t)
		recoveredIncident(t, s)
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err != nil {
			t.Fatal(err)
		}
		if err := r.Resolve(ctx, "inc-1", at.Add(time.Hour), "recovered"); err != nil {
			t.Fatal(err)
		}
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); !errors.Is(err, database.ErrRecurrenceAlreadyRecorded) {
			t.Errorf("先认已写过（重放时据此删日志行、不当成没补）：%v", err)
		}
		if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateStable) || lines != 1 {
			t.Errorf("不动 1 / stable / 1：%d / %s / %d", n, state, lines)
		}
	})

	t.Run("没有这起事件", func(t *testing.T) {
		_, r, _ := openSQLiteStoreWithConn(t)
		if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), recurEntry(at)); err == nil {
			t.Error("没有这起事件应失败")
		}
		timeline, err := r.GetTimeline(ctx, "inc-1")
		if err != nil || len(timeline) != 0 {
			t.Errorf("不留孤立的时间线：%d %v", len(timeline), err)
		}
	})
}
