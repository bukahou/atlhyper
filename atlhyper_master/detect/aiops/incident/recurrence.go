// atlhyper_master_v2/aiops/incident/recurrence.go
// 复发的落库与停机后的补写：复发是唯一丢了之后不会再被看到的事件变化（建事件、升级、恢复、关闭丢了，状态机按快照会再走一遍），
// 所以排进写入队列的同时记进复发日志（主库旁边另一个 SQLite 文件），停机时没写进主库的，下次启动补写
package incident

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// WithRecurrenceJournal 接上复发日志；nil = 不记（复发只排在内存里的写入队列，停机时没写成就丢）。须在写入开始之前调用
func (s *Store) WithRecurrenceJournal(journal database.RecurrenceJournal) *Store {
	s.journal = journal
	return s
}

// recurredWrites 恢复观察 → 警告：复发次数、状态与复发时间线（一步、同一个事务），再写峰值严重度、根因与成员、信号，
// 最后删掉复发日志里这一行。
// 前三项拆成几步时，中途写失败、之后停机丢了积压，库里会留下「次数加了、状态还是恢复观察、没有复发时间线」，
// 重启后同一次复发还会再加一次
func (s *Store) recurredWrites(ctx context.Context, t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	id := t.IncidentID
	// 「复发」记在这一段开始出问题的时刻（与建事件时事件的开始时间同一个口径）：按段算的开始、调查的时间窗都从它取。
	// 同一起事件每次复发的这一时刻不同，同一次复发重投时相同：与事件号一起是幂等键
	at := t.At
	if !t.EpisodeStartedAt.IsZero() && t.EpisodeStartedAt.Before(at) {
		at = t.EpisodeStartedAt
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at, EventType: aiops.TimelineRecurrence,
		EntityKey: t.RootCause, Detail: fmt.Sprintf("复发 (风险 %s)", displayRisk(t.RFinal))}
	journaled := s.journalRecurrence(ctx, string(aiops.StateWarning), entry)

	writes := []pendingWrite{
		{"记录复发 " + id, func(ctx context.Context) error {
			err := s.repo.RecordRecurrence(ctx, id, string(aiops.StateWarning), entry)
			if errors.Is(err, database.ErrRecurrenceAlreadyRecorded) {
				log.Info("这次复发已经写过，不再加一次", "id", id, "at", at)
				return nil
			}
			return err
		}},
		s.severityWrite(t),
	}
	writes = append(writes, s.leadWrites(t, risk)...)
	writes = append(writes, s.leadSignalWrites(id, t.At, risk)...)
	if journaled {
		writes = append(writes, s.clearJournalWrite(id, at))
	}
	return writes
}

// journalRecurrence 复发排进写入队列之前先记进复发日志；没接日志或没记成时返回 false（照常排进队列，只是停机时没写成就补不回）
func (s *Store) journalRecurrence(ctx context.Context, state string, entry *database.AIOpsIncidentTimeline) bool {
	if s.journal == nil {
		return false
	}
	err := s.journal.RecordPending(ctx, database.PendingRecurrence{
		IncidentID: entry.IncidentID, RecurredAt: entry.Timestamp, State: state,
		EventType: entry.EventType, EntityKey: entry.EntityKey, Detail: entry.Detail, JournaledAt: s.clock(),
	})
	if err != nil {
		log.Error("复发没记进复发日志：主库这次若到停机都没写成，重启后补不回", "id", entry.IncidentID, "err", err)
		return false
	}
	return true
}

// clearJournalWrite 复发那几步的最后一步：主库写成（或放弃）之后删掉复发日志里这一行。
// 删不掉只记 Warn、不算失败（不堵后面的写入）：剩下的那一行下次启动重放时按幂等键认出已写过，再删
func (s *Store) clearJournalWrite(incidentID string, at time.Time) pendingWrite {
	return pendingWrite{"删掉复发日志 " + incidentID, func(ctx context.Context) error {
		if err := s.journal.ClearPending(ctx, incidentID, at); err != nil {
			log.Warn("复发日志里这一行没删掉，下次启动重放时核对", "id", incidentID, "at", at, "err", err)
		}
		return nil
	}}
}

// RecurrenceReplay 一次启动时重放复发日志的结果（行数）
type RecurrenceReplay struct {
	Applied         int // 补写进主库
	AlreadyRecorded int // 主库里已经有（停机前写成了，只是日志没删）
	Abandoned       int // 没有补：事件不存在或已关闭（不重开），或重试也不会成的错误
}

// 重放结果（日志与指标里的取值）
const (
	replayApplied         = "applied"
	replayAlreadyRecorded = "already_recorded"
	replayAbandoned       = "abandoned"
)

// ReplayRecurrenceJournal 启动时、恢复进行中的事件之前，把复发日志里剩下的补写进主库，逐行删掉。
//
// 每行在主库一个事务里写（RecordRecurrence）：同一时刻已有复发时间线的算已写过；已关闭的不重开（记 Warn）。
// 不发任何变化（通知、调查、复盘）：停机前这次复发已经照常发过。
// 读不出日志、或主库暂时写不进（写锁被占）时返回错误、剩下的行留着，由调用方重试（按幂等键，重试不会多补）；
// 重试也不会成的错误按放弃记 Error，与写入队列的规矩一样
func (s *Store) ReplayRecurrenceJournal(ctx context.Context) (RecurrenceReplay, error) {
	var report RecurrenceReplay
	if s.journal == nil {
		return report, nil
	}
	metrics := s.writeMetrics()
	pending, err := s.journal.ListPending(ctx)
	if err != nil {
		return report, fmt.Errorf("读复发日志: %w", err)
	}
	if len(pending) == 0 {
		log.Info("复发日志里没有要补写的")
		return report, nil
	}
	for _, p := range pending {
		entry := &database.AIOpsIncidentTimeline{IncidentID: p.IncidentID, Timestamp: p.RecurredAt, EventType: p.EventType,
			EntityKey: p.EntityKey, Detail: p.Detail}
		err := s.repo.RecordRecurrence(ctx, p.IncidentID, p.State, entry)
		result := replayApplied
		switch {
		case err == nil:
			report.Applied++
			log.Info("补写了停机前没写进库的复发", "id", p.IncidentID, "at", p.RecurredAt, "journaledAt", p.JournaledAt)
		case errors.Is(err, database.ErrRecurrenceAlreadyRecorded):
			report.AlreadyRecorded++
			result = replayAlreadyRecorded
		case errors.Is(err, database.ErrRecurrenceNotApplied):
			report.Abandoned++
			result = replayAbandoned
			log.Warn("复发没有补写：事件不存在或已关闭（不重开）", "id", p.IncidentID, "at", p.RecurredAt)
		case database.IsTransientWriteError(err):
			metrics.countReplays(ctx, report)
			return report, fmt.Errorf("补写事件 %s 的复发: %w", p.IncidentID, err)
		default:
			report.Abandoned++
			result = replayAbandoned
			log.Error("补写复发失败，已放弃", "id", p.IncidentID, "at", p.RecurredAt, "err", err)
		}
		if err := s.journal.ClearPending(ctx, p.IncidentID, p.RecurredAt); err != nil {
			log.Warn("复发日志里这一行没删掉，下次启动再核对", "id", p.IncidentID, "result", result, "err", err)
		}
	}
	metrics.countReplays(ctx, report)
	log.Info("复发日志重放完成", "applied", report.Applied, "alreadyRecorded", report.AlreadyRecorded, "abandoned", report.Abandoned)
	return report, nil
}
