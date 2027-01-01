package expected

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// windowReadTimeout 读维护时段最多等多久（在快照处理的主路径上）
const windowReadTimeout = 3 * time.Second

// Windows 全部维护时段（database.MaintenanceWindowRepository 满足）
type Windows interface {
	List(ctx context.Context) ([]*database.MaintenanceWindow, error)
}

// WindowJudge 维护时段里的中断：时段开始之后才出的问题，不管哪一类信号，到时段结束之前都是计划内的
type WindowJudge struct {
	windows Windows
}

// NewWindowJudge 创建
func NewWindowJudge(windows Windows) *WindowJudge { return &WindowJudge{windows: windows} }

// Kind 见 Source
func (j *WindowJudge) Kind() string { return aiops.ExpectedKindWindow }

// Expect 见 Judge：出问题的时刻与现在都落在时段的同一次里才算；不知道什么时候出的问题时用现在
func (j *WindowJudge) Expect(ctx context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	ctx, cancel := context.WithTimeout(ctx, windowReadTimeout)
	defer cancel()
	windows, err := j.windows.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读维护时段: %w", err)
	}
	since := q.BrokeAt
	if since.IsZero() {
		since = q.Now
	}
	namespace, _, _ := aiops.SplitEntityKey(q.Subject)
	match, err := maintenance.Covering(windows, maintenance.Target{ClusterID: q.ClusterID, Namespace: namespace, Subject: q.Subject}, since, q.Now)
	if err != nil || match == nil {
		return nil, err
	}
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindWindow, Ref: strconv.FormatInt(match.Window.ID, 10), Label: match.Window.Name,
		Until: match.Occurrence.EndsAt}, nil
}

// Review 见 Judge：只看记下的截止时刻，不回头读时段（之后改、停用、删掉时段不影响已经记下的）。
// 时段里又出了别的问题照旧算计划内；时段里就恢复了的，也到结束才能关
func (j *WindowJudge) Review(_ context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	switch {
	case q.Now.Before(e.Until):
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	case q.State == aiops.InterruptionUp:
		return aiops.InterruptionReview{Verdict: aiops.InterruptionClosable}
	case q.State == aiops.InterruptionUnknown && !q.Now.After(e.Until.Add(unknownGrace)):
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	case q.State == aiops.InterruptionUnknown:
		return overdue(aiops.OverdueCannotTell)
	case q.BrokeAt.After(e.Until):
		return overdue(aiops.OverdueNotCovered) // 时段里已经恢复，结束后又断了一次
	}
	return overdue(aiops.OverdueWindowEnded)
}
