// 深度分析状态跟踪（内存）
//
// 深度分析是「后台执行、前端轮询」：此前前端只能轮询报告列表，失败无记录、超过 60s 即放弃，
// 用户看到的只有「没反应」。这里按事件记录最近一次分析的状态与错误码，供状态接口查询。
// Master 重启即丢失 —— 此时进行中的分析本身也已中断，前端据「查不到」提示重试。
package investigation

import (
	"errors"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 分析状态
const (
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// jobRetention 已结束记录的保留期（足够前端取到结果）
const jobRetention = 30 * time.Minute

// AnalysisJob 某事件最近一次深度分析的状态
type AnalysisJob struct {
	IncidentID string     `json:"incidentId"`
	State      string     `json:"state"`               // running / succeeded / failed
	ErrorCode  string     `json:"errorCode,omitempty"` // 失败时：ai.Code*
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// QueuedBehind > 0 = 还没开始：自动调查同时最多查这么多起，在等前面的结束（State 仍是 running）；开始后为 0
	QueuedBehind int `json:"queuedBehind,omitempty"`
	// replaced 排队时被人点的那次接过去即关闭
	replaced chan struct{}
	// RequestedBy 手动发起的人（自动触发为空）；Note 发起时补充的说明
	RequestedBy string `json:"requestedBy,omitempty"`
	Note        string `json:"note,omitempty"`
	// Steps 已完成的各轮（成功后以报告里存的为准；失败时就是这一次的全部步骤）
	Steps []ai.AnalyzeStep `json:"steps,omitempty"`
	// ReportRejections 交的报告被退回了几次（errorCode = ai_report_rejected 时）；RejectedParts 最后一次不合格的栏（Section*）
	ReportRejections int      `json:"reportRejections,omitempty"`
	RejectedParts    []string `json:"rejectedParts,omitempty"`
}

type analysisJobs struct {
	mu   sync.Mutex
	jobs map[string]*AnalysisJob
	now  func() time.Time
}

func newAnalysisJobs(now func() time.Time) *analysisJobs {
	return &analysisJobs{jobs: map[string]*AnalysisJob{}, now: now}
}

// start 登记一次分析；queuedBehind > 0 = 自动调查的名额满了，先排队（值是同时最多几起）。
// 同一事件已在进行中则返回 nil（不重复启动，说明也不排队）；还在排队、而这次是人点的，由这次接过去（排着的那次经 replaced 得知）
func (a *analysisJobs) start(req AnalysisRequest, queuedBehind int) *AnalysisJob {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pruneLocked()
	if j, ok := a.jobs[req.IncidentID]; ok && j.State == JobRunning {
		if j.QueuedBehind == 0 || req.Trigger != aiops.TriggerManual {
			return nil
		}
		close(j.replaced)
	}
	entry := &AnalysisJob{IncidentID: req.IncidentID, State: JobRunning, StartedAt: a.now(), QueuedBehind: queuedBehind,
		RequestedBy: req.RequestedBy, Note: req.Note, replaced: make(chan struct{})}
	a.jobs[req.IncidentID] = entry
	return entry
}

// begin 排队的轮到了：开始时刻从现在算。等的期间已被人点的那次接过去时返回 false
func (a *analysisJobs) begin(entry *AnalysisJob) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jobs[entry.IncidentID] != entry {
		return false
	}
	entry.QueuedBehind, entry.StartedAt = 0, a.now()
	return true
}

// isCurrent 这起事件现在登记的还是不是这一次（没被人点的那次接过去）
func (a *analysisJobs) isCurrent(entry *AnalysisJob) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.jobs[entry.IncidentID] == entry
}

// drop 排着的这一次不查了：拿掉登记（没开始，不算成功也不算失败）；已被人点的那次接过去的不动
func (a *analysisJobs) drop(entry *AnalysisJob) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jobs[entry.IncidentID] == entry {
		delete(a.jobs, entry.IncidentID)
	}
}

// finish 登记结束：err 为 nil → succeeded，否则 failed + 错误码
func (a *analysisJobs) finish(incidentID string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.jobs[incidentID]
	if !ok {
		return
	}
	t := a.now()
	j.FinishedAt = &t
	if err != nil {
		j.State, j.ErrorCode = JobFailed, ai.ErrorCode(err)
		var rejected *ai.ReportRejectedError
		if errors.As(err, &rejected) {
			j.ReportRejections, j.RejectedParts = rejected.Rejections, rejectedParts(rejected.Issues)
		}
		return
	}
	j.State, j.ErrorCode = JobSucceeded, ""
}

// addStep 记下进行中的分析完成了一轮（不在进行中的忽略）
func (a *analysisJobs) addStep(incidentID string, step ai.AnalyzeStep) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if j, ok := a.jobs[incidentID]; ok && j.State == JobRunning {
		j.Steps = append(j.Steps, step)
	}
}

// get 返回状态副本
func (a *analysisJobs) get(incidentID string) (AnalysisJob, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.jobs[incidentID]
	if !ok {
		return AnalysisJob{}, false
	}
	cp := *j
	cp.Steps = slices.Clone(j.Steps)
	cp.RejectedParts = slices.Clone(j.RejectedParts)
	return cp, true
}

// rejectedParts 退回的各处属于哪几栏（去重、按出现的先后；分不出栏的算结构不合）
func rejectedParts(issues []toolkit.ParamIssue) []string {
	var parts []string
	for _, is := range issues {
		part := is.Section
		if part == "" {
			part = report.SectionStructure
		}
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	return parts
}

func (a *analysisJobs) pruneLocked() {
	cutoff := a.now().Add(-jobRetention)
	for id, j := range a.jobs {
		if j.FinishedAt != nil && j.FinishedAt.Before(cutoff) {
			delete(a.jobs, id)
		}
	}
}
