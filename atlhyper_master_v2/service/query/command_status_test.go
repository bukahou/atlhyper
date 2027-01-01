package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

type stubCommandHistory struct {
	database.CommandHistoryRepository
	rows map[string]*database.CommandHistory
}

func (s *stubCommandHistory) GetByCommandID(_ context.Context, id string) (*database.CommandHistory, error) {
	return s.rows[id], nil
}

// 内存队列里没有（已清出或主控重启过）时，从指令历史里读；结果只带结论与失败类别，不带输出
func TestGetCommandStatus_FallsBackToHistory(t *testing.T) {
	finished := time.Date(2026, 11, 29, 13, 15, 2, 0, time.UTC)
	history := &stubCommandHistory{rows: map[string]*database.CommandHistory{
		"cmd-old": {
			CommandID: "cmd-old", ClusterID: "demo", Status: "failed",
			Result:    `{"commandId":"cmd-old","success":false,"output":"secret-data","code":"rejected","executedAt":"2026-11-29T13:15:02Z"}`,
			CreatedAt: finished.Add(-2 * time.Second), FinishedAt: &finished,
		},
	}}
	q := NewOverviewQuery(nil, &mockBusForOverview{}, nil, history)

	got, err := q.GetCommandStatus(context.Background(), "cmd-old")
	if err != nil || got == nil {
		t.Fatalf("got %v, %v", got, err)
	}
	if got.ClusterID != "demo" || got.Status != "failed" || got.FinishedAt == nil {
		t.Errorf("status = %+v", got)
	}
	if got.Result == nil || got.Result.Success || got.Result.Code != command.CodeRejected {
		t.Errorf("result = %+v", got.Result)
	}
	if got.Result != nil && got.Result.Output != "" {
		t.Errorf("历史结果不得带输出")
	}

	if missing, err := q.GetCommandStatus(context.Background(), "nope"); err != nil || missing != nil {
		t.Errorf("都没有时应为 nil, nil：%v %v", missing, err)
	}

	live := &command.Status{CommandID: "cmd-live", Status: "running"}
	q = NewOverviewQuery(nil, &mockBusForOverview{status: live}, nil, history)
	if got, _ := q.GetCommandStatus(context.Background(), "cmd-live"); got != live {
		t.Errorf("内存里有时以内存为准")
	}
}

// 历史里记为结果未知的（主控重启或结果写不进历史）：状态查询照样给结果未知，不给等待执行
func TestGetCommandStatus_UnknownFromHistory(t *testing.T) {
	history := &stubCommandHistory{rows: map[string]*database.CommandHistory{
		"cmd-lost": {CommandID: "cmd-lost", ClusterID: "demo", Status: command.StatusUnknown, CreatedAt: time.Now().Add(-time.Hour)},
	}}
	q := NewOverviewQuery(nil, &mockBusForOverview{}, nil, history)
	got, err := q.GetCommandStatus(context.Background(), "cmd-lost")
	if err != nil || got == nil || got.Status != command.StatusUnknown || got.Result != nil {
		t.Errorf("got %+v, %v", got, err)
	}
}
