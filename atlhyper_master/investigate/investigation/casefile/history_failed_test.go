package casefile

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
)

// historyFailingRepo 读历史事件失败
type historyFailingRepo struct{ *casefiletest.MockIncidentRepo }

func (historyFailingRepo) ListByEntity(context.Context, string, []string, time.Time) ([]*database.AIOpsIncident, error) {
	return nil, errors.New("database is locked")
}

// 读历史事件失败时给模型的上下文写明「没读到」，不写成「无」（那会让模型说此前没有同类事件）；
// 阳性对照：读到空的时候照旧写「无」
func TestContext_HistoryReadFailedIsNotNone(t *testing.T) {
	historical := func(repo database.AIOpsIncidentRepository) string {
		t.Helper()
		e := &Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}
		ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
		if err != nil {
			t.Fatal(err)
		}
		return prompts.BuildBackgroundPrompt(ev.PromptContext(0)).User
	}
	failed := historical(historyFailingRepo{casefiletest.SandboxIncident()})
	if strings.Contains(failed, "历史相似事件: 无") || !strings.Contains(failed, "历史相似事件: 没读到") {
		t.Fatalf("读失败时要写明没读到：\n%s", failed)
	}
	if empty := historical(casefiletest.SandboxIncident()); !strings.Contains(empty, "历史相似事件: 无") {
		t.Fatalf("读到空的照旧写无：\n%s", empty)
	}
}
