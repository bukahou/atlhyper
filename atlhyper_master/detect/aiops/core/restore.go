// restore.go 重启后从库里取回还没关闭的事件，读失败时等一会儿再试。

package core

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// restoreRetryWaits 启动时读没关闭的事件失败后，隔多久再读（逐次加长）；全部用完仍失败则启动失败
var restoreRetryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// restoreActiveIncidents 按 restoreRetryWaits 重试 replayThenReload：补写按事件号 + 时刻幂等、读失败之前不改状态机，重试是安全的
func (e *engine) restoreActiveIncidents(ctx context.Context) error {
	err := e.replayThenReload(ctx)
	for _, wait := range restoreRetryWaits {
		if err == nil {
			return nil
		}
		log.Warn("恢复进行中的事件失败（补写复发或读没关闭的事件），稍后重试", "after", wait, "err", err)
		if e.waitRetry(ctx, wait) != nil {
			return err
		}
		err = e.replayThenReload(ctx)
	}
	return err
}

// replayThenReload 复发日志里剩下的先补写进库（不发变化，停机前已发过），再按库里的状态恢复状态机：
// 补写之后状态机读到的是复发之后的状态（警告、次数加一），从那里接着走
func (e *engine) replayThenReload(ctx context.Context) error {
	if _, err := e.incidentStore.ReplayRecurrenceJournal(ctx); err != nil {
		return err
	}
	if err := e.loadNewUsuals(ctx); err != nil {
		return err
	}
	return e.reloadActiveIncidents(ctx)
}

// waitRetry 等 d 再重试；ctx 结束时提前返回它的错误。测试换成不等的
func (e *engine) waitRetry(ctx context.Context, d time.Duration) error {
	if e.retrySleep != nil {
		return e.retrySleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// reloadActiveIncidents 从 DB 加载未关闭事件，按主体恢复到状态机。
// 条目里随事件走的各项（是否升级过、峰值、严重度、复发次数、发生时刻、观察期起点）都从库里取回。
// 读不出来时返回 error、不动状态机（与「库里没有进行中的事件」区分开）
func (e *engine) reloadActiveIncidents(ctx context.Context) error {
	incidents, err := e.incidentStore.OpenIncidents(ctx)
	if err != nil {
		return err
	}

	count := 0
	now := time.Now()
	for _, inc := range incidents {
		if inc.State == aiops.StateStable {
			continue
		}
		e.restoreExpected(inc)
		e.blames.note(inc.ID, inc.Blamed)
		if e.restoreExternal(ctx, inc) {
			continue // 告警条件、自带检测（外部探测）开的事件由条件模块自己恢复，不交给状态机；还在进行的放回归并的候选
		}
		if existing := e.sm.GetEntry(inc.ClusterID, inc.Subject); existing != nil {
			continue // 列表按最近活动倒序（OpenIncidents）：同一主体只恢复最近活动的那条
		}
		entry := &aiops.StateMachineEntry{
			ClusterID:       inc.ClusterID,
			SubjectKey:      inc.Subject,
			CurrentState:    inc.State,
			IncidentID:      inc.ID,
			LastEvaluatedAt: now.Unix(),
			ReachedIncident: inc.EscalatedAt != nil,
			PeakRisk:        inc.PeakRisk,
			Severity:        inc.Severity,
			Recurrence:      inc.Recurrence,
			RootCause:       inc.RootCause,
			OccurrenceTimes: e.incidentStore.OccurrenceTimes(ctx, inc.ID, inc.StartedAt),
		}
		if inc.RootCause != "" {
			// 源头开始出问题的时刻只在内存里：重启后取事件开始（不晚于源头出问题后开事件的时刻），之后新出现的成员不会早于它
			entry.RootOnset = inc.StartedAt.Unix()
		}
		// 这一轮异常的起点 = 最近一次「发生」（建事件或复发）；时间线里取全量，不受 24 小时窗口影响
		if n := len(entry.OccurrenceTimes); n > 0 {
			entry.EpisodeStartedAt = entry.OccurrenceTimes[n-1]
		}
		if inc.State == aiops.StateRecovery {
			// 观察期的起点只在内存里，重启后从时间线取回；取不到时由状态机从现在起计
			if startedAt, ok := e.incidentStore.RecoveryStartedAt(ctx, inc.ID); ok {
				entry.RecoveryStartedAt = startedAt.Unix()
			}
		}
		e.sm.RestoreEntry(entry)
		e.resumeNodeReadings(ctx, inc)
		e.resumeSustained(ctx, inc, time.Unix(entry.EpisodeStartedAt, 0).UTC())
		count++
	}
	log.Info("活跃事件恢复到状态机", "count", count)
	return nil
}
