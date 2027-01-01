package agentsdk

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// fakeCmdRepo 只实现 persistResult 用到的两个方法，其余方法未实现（调用即 panic）。
type fakeCmdRepo struct {
	database.CommandHistoryRepository
	row   *database.CommandHistory
	known []string // 另有历史、还在等待中的指令
}

func (f *fakeCmdRepo) GetByCommandID(_ context.Context, _ string) (*database.CommandHistory, error) {
	return f.row, nil
}

func (f *fakeCmdRepo) UpdateFrom(_ context.Context, cmd *database.CommandHistory, _ ...string) (bool, error) {
	f.row = cmd
	return true, nil
}

func (f *fakeCmdRepo) RecordResult(_ context.Context, r database.ResultRecord) (database.ResultOutcome, error) {
	if f.row == nil {
		return database.ResultNoRecord, nil
	}
	if r.Reporter != "" && f.row.ClusterID != "" && f.row.ClusterID != r.Reporter {
		return database.ResultNotOwned, nil
	}
	f.row.Status, f.row.Result = r.Status, r.ResultJSON
	return database.ResultStored, nil
}

// Claim row 是哪条指令的历史就占哪条，known 里的也占得到，别的没有历史
func (f *fakeCmdRepo) Claim(_ context.Context, cmdID string, _ time.Time) (database.CommandClaim, error) {
	if slices.Contains(f.known, cmdID) {
		return database.CommandClaimed, nil
	}
	if f.row == nil || f.row.CommandID != cmdID {
		return database.CommandClaimNoRecord, nil
	}
	return database.CommandClaimed, nil
}

// 指令历史只保存执行结论，Output（读类指令的原始内容）不落库。
func TestPersistResult_NeverStoresOutput(t *testing.T) {
	repo := &fakeCmdRepo{row: &database.CommandHistory{
		CommandID: "c1", Action: command.ActionGetSecret, Status: command.StatusRunning, CreatedAt: time.Now(),
	}}
	s := &Server{cmdRepo: repo}

	_, _ = s.persistResult(context.Background(), "", "c1", &command.Result{CommandID: "c1", Success: true, Output: `{"password":"hunter2"}`})

	if strings.Contains(repo.row.Result, "hunter2") || strings.Contains(repo.row.Result, `"output"`) {
		t.Errorf("落库结果不得含 output，得到 %s", repo.row.Result)
	}
	if repo.row.Status != command.StatusSuccess {
		t.Errorf("status = %q，期望 success", repo.row.Status)
	}
}
