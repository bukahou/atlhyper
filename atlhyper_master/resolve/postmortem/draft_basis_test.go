package postmortem

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// basisDrafter 起草：按 evidenceAt 的情况、依据 reportID 那份调查写；during 在写的时候让事件变一下
type basisDrafter struct {
	fakeDrafter
	evidenceAt time.Time
	reportID   int64
	during     func()
}

func (f *basisDrafter) DraftPostmortem(ctx context.Context, id string, times model.PostmortemTimes, by *toolbase.Actor) (*model.DraftedPostmortem, error) {
	if f.during != nil {
		f.during()
	}
	out, err := f.fakeDrafter.DraftPostmortem(ctx, id, times, by)
	if out != nil {
		out.EvidenceAt, out.ReportID = f.evidenceAt, f.reportID
	}
	return out, err
}

func analysis(id int64, at time.Time) *database.AIReport {
	return &database.AIReport{ID: id, Role: reportRoleAnalysis, Findings: `{"rootCause":{}}`, CreatedAt: at}
}

func draftNow(t *testing.T, s *Service, replaceEdited bool) *model.Postmortem {
	t.Helper()
	if _, err := s.Draft(context.Background(), "inc-1", toolbase.UserActor(7, "alice", 2), replaceEdited); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	p, err := s.Get(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// 草稿记住依据哪一份调查、按几点的情况写的：写稿的几分钟里交上来的调查、之后又复发都标出来（各说各的），不自动重新起草；
// 重新起草之后不再标
func TestDraft_StaleAgainstItsBasis(t *testing.T) {
	d := detail(aiops.StateRecovery, "critical")
	d.LastActiveAt = t0
	started := t0.Add(50 * time.Minute) // 开始取材料；写完在 t0+60 分
	dr := &basisDrafter{evidenceAt: started, reportID: 7}
	s, _ := newService(t, d, dr, 2)
	reports := []*database.AIReport{analysis(7, t0.Add(20*time.Minute))}
	s.reports = fakeReports{list: reports}
	dr.during = func() {
		s.reports = fakeReports{list: append([]*database.AIReport{analysis(8, started.Add(3*time.Minute))}, reports...)}
	}

	p := draftNow(t, s, false)
	if !p.DraftStale || !slices.Equal(p.DraftStaleBy, []string{model.PostmortemStaleInvestigation}) {
		t.Errorf("写稿时又交了一份调查：%v %v", p.DraftStale, p.DraftStaleBy)
	}
	if p.DraftedBy.ReportID != 7 || p.DraftedBy.EvidenceAt != started.Format(time.RFC3339) {
		t.Errorf("依据要读得出来：%+v", p.DraftedBy)
	}

	d.Recurrence, d.LastActiveAt = 1, started.Add(2*time.Minute) // 写稿时又复发、又恢复了
	if p, _ = s.Get(context.Background(), "inc-1"); !slices.Equal(p.DraftStaleBy, []string{model.PostmortemStaleInvestigation, model.PostmortemStaleRecurred}) {
		t.Errorf("又复发了也写明：%v", p.DraftStaleBy)
	}
	if dr.calls != 1 {
		t.Errorf("不自动重新起草：%d 次", dr.calls)
	}

	dr.during, dr.evidenceAt, dr.reportID = nil, t0.Add(55*time.Minute), 8
	if p = draftNow(t, s, false); p.DraftStale || len(p.DraftStaleBy) != 0 {
		t.Errorf("按最新的重新起草之后不再标：%v", p.DraftStaleBy)
	}
}

// 有人写过或改过的稿：重新起草要先确认，不确认时什么都不动；确认后换成新稿、不再算改过。原样保存不算改过
func TestDraft_DoesNotReplaceHumanWords(t *testing.T) {
	dr := &basisDrafter{}
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 2)
	ctx := context.Background()
	p := draftNow(t, s, false)
	same := p.Sections
	if p, _ = s.Update(ctx, "inc-1", model.PostmortemUpdate{Sections: &same, ActionItems: p.ActionItems}); p.Edited {
		t.Error("原样保存不算改过")
	}
	mine := model.PostmortemSections{Summary: "我写的", Improvements: []string{}}
	if p, _ = s.Update(ctx, "inc-1", model.PostmortemUpdate{Sections: &mine}); !p.Edited {
		t.Error("改了正文：算改过")
	}
	if _, err := s.Draft(ctx, "inc-1", toolbase.UserActor(7, "alice", 2), false); !errors.Is(err, model.ErrPostmortemEdited) {
		t.Errorf("没确认时拒绝：%v", err)
	}
	s.wg.Wait()
	if p, _ = s.Get(ctx, "inc-1"); p.Sections.Summary != "我写的" || dr.calls != 1 {
		t.Errorf("人写的字还在、没调模型：%q %d", p.Sections.Summary, dr.calls)
	}
	if p = draftNow(t, s, true); p.Sections.Summary == "我写的" || p.Edited {
		t.Errorf("确认后换成新稿：%q %v", p.Sections.Summary, p.Edited)
	}
}
