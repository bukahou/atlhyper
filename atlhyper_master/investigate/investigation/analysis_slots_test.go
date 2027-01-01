package investigation

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// gatedAI 每次深度分析进来就停住，放一次行才结束一次；记下同时最多几个
type gatedAI struct {
	*mockAIService
	release chan struct{}
	now     atomic.Int32
	peak    atomic.Int32
	total   atomic.Int32
}

func (s *gatedAI) Analyze(ctx context.Context, _ *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	s.total.Add(1)
	n := s.now.Add(1)
	defer s.now.Add(-1)
	for {
		if p := s.peak.Load(); n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	select {
	case <-s.release:
		return nil, fmt.Errorf("桩：不真的给结论")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// parallelRepo 几起一起查时共用的事件仓库：列表不记条件（那个替身的 List 会写自己），时间线只数条数
type parallelRepo struct {
	*casefiletest.MockIncidentRepo
	added *atomic.Int32
}

func (parallelRepo) List(context.Context, database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	return nil, nil
}

func (r parallelRepo) AddTimeline(context.Context, *database.AIOpsIncidentTimeline) error {
	if r.added != nil {
		r.added.Add(1)
	}
	return nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("5 秒内没等到：%s", what)
}

func slotsSetup(t *testing.T, limit int) (*Enricher, *gatedAI) {
	t.Helper()
	svc := &gatedAI{mockAIService: newMockAIService(""), release: make(chan struct{}, 16)}
	e := NewEnricher(casefile.Sources{IncidentRepo: parallelRepo{MockIncidentRepo: casefiletest.SandboxIncident()}, ReportRepo: &safeReportRepo{}}, svc)
	e.SetMaxAutoInvestigations(limit)
	t.Cleanup(e.Stop)
	return e, svc
}

func autoRequest(id string) AnalysisRequest {
	return AnalysisRequest{IncidentID: id, Trigger: aiops.TriggerAutoEscalation}
}

// 一下子来很多起：自动的同时最多查 limit 起，其余标成在排队（不算开始）；前面的查完，排着的接着开始，开始时刻从轮到算起
func TestAutoInvestigations_QueueBeyondLimit(t *testing.T) {
	e, svc := slotsSetup(t, 2)
	for i := range 5 {
		if !e.TriggerAnalysis(autoRequest(fmt.Sprintf("inc-%d", i))) {
			t.Fatalf("第 %d 起应接下（查或排队）", i)
		}
	}
	eventually(t, "两起在查", func() bool { return svc.now.Load() == 2 })
	queued := 0
	for i := range 5 {
		if job, ok := e.AnalysisStatus(fmt.Sprintf("inc-%d", i)); ok && job.State == JobRunning && job.QueuedBehind == 2 {
			queued++
		}
	}
	if queued != 3 {
		t.Fatalf("在排队的应有 3 起：%d", queued)
	}
	if e.TriggerAnalysis(autoRequest("inc-4")) {
		t.Error("已经在排队的，自动的不再排第二次")
	}

	last, _ := e.AnalysisStatus("inc-4")
	time.Sleep(20 * time.Millisecond)
	for range 5 {
		svc.release <- struct{}{}
	}
	eventually(t, "五起都查过", func() bool { return svc.total.Load() == 5 && svc.now.Load() == 0 })
	if peak := svc.peak.Load(); peak != 2 {
		t.Errorf("同时最多 %d 起，应为 2", peak)
	}
	done, _ := e.AnalysisStatus("inc-4")
	if done.QueuedBehind != 0 || !done.StartedAt.After(last.StartedAt) {
		t.Errorf("开始时刻应从轮到时算起：排队时 %v，轮到后 %+v", last.StartedAt, done)
	}
}

// 人点的不排队、也不占自动的名额；点的正是在排队的那一起时，由这一次接过去，排着的那次不再查
func TestAutoInvestigations_ManualDoesNotWait(t *testing.T) {
	e, svc := slotsSetup(t, 1)
	e.TriggerAnalysis(autoRequest("inc-0"))
	eventually(t, "第一起在查", func() bool { return svc.now.Load() == 1 })
	e.TriggerAnalysis(autoRequest("inc-1"))

	if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-1", Trigger: aiops.TriggerManual, RequestedBy: "alice"}) {
		t.Fatal("排队时人点了，应马上开始")
	}
	eventually(t, "人点的在查", func() bool { return svc.now.Load() == 2 })
	job, _ := e.AnalysisStatus("inc-1")
	if job.QueuedBehind != 0 || job.RequestedBy != "alice" {
		t.Errorf("现在进行中的应是人点的那次：%+v", job)
	}
	for range 3 {
		svc.release <- struct{}{}
	}
	eventually(t, "都结束", func() bool { return svc.now.Load() == 0 })
	time.Sleep(50 * time.Millisecond)
	if n := svc.total.Load(); n != 2 {
		t.Errorf("排着的那次被接过去，不该再查：一共调了 %d 次，应为 2", n)
	}
}

// 停机时前面的那起也在结束、名额跟着空出来：名额与停机同时等到，排着的一次都不开始
func TestAutoInvestigations_SlotFreedByStop(t *testing.T) {
	for range 50 {
		e := NewEnricher(casefile.Sources{IncidentRepo: parallelRepo{MockIncidentRepo: casefiletest.SandboxIncident()}, ReportRepo: &safeReportRepo{}}, newMockAIService(""))
		e.SetMaxAutoInvestigations(1)
		req := autoRequest("inc-1")
		entry := e.jobs.start(req, 1)
		e.Stop()
		if _, started := e.waitForSlot(entry, req); started {
			t.Fatal("正在停机，排着的不该开始")
		}
		if job, _ := e.AnalysisStatus("inc-1"); job.State == JobRunning {
			t.Fatalf("停机后不再是进行中：%+v", job)
		}
		if n := len(e.autoSlots); n != 0 {
			t.Fatalf("名额还回去：还占着 %d 个", n)
		}
	}
}

// 排着队时停机：不调模型，也不记「没有完成」（重启后按没做的再定）
func TestAutoInvestigations_StopWhileQueued(t *testing.T) {
	svc := &gatedAI{mockAIService: newMockAIService(""), release: make(chan struct{})}
	repo := parallelRepo{MockIncidentRepo: casefiletest.SandboxIncident(), added: &atomic.Int32{}}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &safeReportRepo{}}, svc)
	e.SetMaxAutoInvestigations(1)
	e.TriggerAnalysis(autoRequest("inc-0"))
	eventually(t, "第一起在查", func() bool { return svc.now.Load() == 1 })
	e.TriggerAnalysis(autoRequest("inc-1"))
	e.Stop()
	if n := svc.total.Load(); n != 1 {
		t.Errorf("排着的不该再调模型：%d", n)
	}
	if n := repo.added.Load(); n != 0 {
		t.Errorf("停机不记没有完成：%d 条", n)
	}
	if job, _ := e.AnalysisStatus("inc-1"); job.State == JobRunning {
		t.Errorf("停机后不再是进行中：%+v", job)
	}
}
