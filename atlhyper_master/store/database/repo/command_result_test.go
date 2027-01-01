package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/command"
)

// 一份结果记进历史：没有结论的写上（结果未知的也补上）；同样的再来不改；相反的另外留下、只留第一份；
// 没有历史、不属于回报方的集群时说清是哪一种；确定没执行（没被取走、已撤回）的，报失败算一致、报成功算相反
func TestRecordResult_Outcomes(t *testing.T) {
	ctx := context.Background()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	record := func(id, reporter, status, result string) database.ResultOutcome {
		t.Helper()
		got, err := db.Command.RecordResult(ctx, database.ResultRecord{CommandID: id, Reporter: reporter, Status: status, ResultJSON: result, At: at})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for id, status := range map[string]string{"running": command.StatusRunning, "unknown": command.StatusUnknown, "timeout": command.StatusTimeout, "revoked": command.StatusRevoked, "other": command.StatusRunning} {
		row := &database.CommandHistory{CommandID: id, ClusterID: "c1", Action: command.ActionRestart, Status: status, CreatedAt: at.Add(-time.Minute)}
		if err := db.Command.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	for i, tc := range []struct {
		id, reporter, status, result string
		want                         database.ResultOutcome
		stored, conflict             string
	}{
		{"none", "c1", command.StatusSuccess, "a", database.ResultNoRecord, "", ""},
		{"other", "c2", command.StatusSuccess, "a", database.ResultNotOwned, command.StatusRunning, ""},
		{"running", "c1", command.StatusSuccess, "a", database.ResultStored, command.StatusSuccess, ""},
		{"running", "c1", command.StatusSuccess, "b", database.ResultDuplicate, command.StatusSuccess, ""},
		{"running", "c1", command.StatusUnknown, "u", database.ResultDuplicate, command.StatusSuccess, ""},
		{"running", "c1", command.StatusFailed, "c", database.ResultConflict, command.StatusSuccess, "c"},
		{"running", "c1", command.StatusFailed, "d", database.ResultDuplicate, command.StatusSuccess, "c"},
		{"unknown", "", command.StatusFailed, "a", database.ResultStored, command.StatusFailed, ""},
		{"timeout", "c1", command.StatusFailed, "a", database.ResultDuplicate, command.StatusTimeout, ""},
		{"revoked", "c1", command.StatusSuccess, "a", database.ResultConflict, command.StatusRevoked, "a"},
	} {
		if got := record(tc.id, tc.reporter, tc.status, tc.result); got != tc.want {
			t.Errorf("第 %d 条 %s：%d，期望 %d", i+1, tc.id, got, tc.want)
		}
		row, err := db.Command.GetByCommandID(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if row == nil {
			continue
		}
		if row.Status != tc.stored || row.ConflictResult != tc.conflict || (row.ConflictAt != nil) != (tc.conflict != "") {
			t.Errorf("第 %d 条 %s：历史 %s，另一份 %q %v", i+1, tc.id, row.Status, row.ConflictResult, row.ConflictAt)
		}
	}
}
