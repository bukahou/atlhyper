package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 写锁一直被占到主控退出：复发的写入积压到停机时丢弃；重启（锁已放开）后复发的次数、状态、时间线各补回一次，
// 状态机按补回的状态接着走；重启这一步不发任何变化（停机前已照常发过）。再重启一次不重复补
func TestRecurrence_BlockedUntilExit_ReplayedOnceOnRestart(t *testing.T) {
	f := newRecurRestartFixture(t)

	before := f.boot(t)
	release := lockRecurrenceWrite(t, f.db.Conn)
	f.recur(before)
	if before.incidentStore.PendingWrites() == 0 {
		t.Fatal("写锁被占时复发的写入应留在队列里（没堵住就测不到）")
	}
	f.stop(t, before)
	if got := f.publishedKinds(); len(got) != 1 || got[0] != aiops.TransitionRecurred {
		t.Fatalf("停机前复发照样发出（写库没写成也发）: %v", got)
	}
	if recurrence, state, lines := f.recurState(t); recurrence != 0 || state != string(aiops.StateRecovery) || lines != 0 {
		t.Fatalf("前提：停机时复发没写进主库，实际 次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
	}
	if n := f.journalRows(t); n != 1 {
		t.Fatalf("停机时没写成的复发留在复发日志里: %d 行", n)
	}
	release()

	for round := 1; round <= 2; round++ {
		after := f.boot(t)
		if recurrence, state, lines := f.recurState(t); recurrence != 1 || state != string(aiops.StateWarning) || lines != 1 {
			t.Fatalf("第 %d 次重启后复发应恰好补回一次: 次数 %d、状态 %s、复发时间线 %d 条", round, recurrence, state, lines)
		}
		entry := after.sm.GetEntry("c1", apiSubject)
		if entry == nil || entry.CurrentState != aiops.StateWarning || entry.Recurrence != 1 {
			t.Fatalf("第 %d 次重启后状态机按补回的状态接着走: %+v", round, entry)
		}
		if got := f.publishedKinds(); len(got) != 0 {
			t.Fatalf("第 %d 次重启时补写不发变化（停机前已发过）: %v", round, got)
		}
		f.stop(t, after)
		if n := f.journalRows(t); n != 0 {
			t.Fatalf("第 %d 次重启补写之后复发日志清空: 剩 %d 行", round, n)
		}
	}
}

// 对照：没有堵，复发当场写成；重启不多记一次
func TestRecurrence_NotBlocked_WrittenOnceAcrossRestart(t *testing.T) {
	f := newRecurRestartFixture(t)

	before := f.boot(t)
	f.recur(before)
	if n := before.incidentStore.PendingWrites(); n != 0 {
		t.Fatalf("没堵时复发当场写成，积压 %d", n)
	}
	f.stop(t, before)

	if n := f.journalRows(t); n != 0 {
		t.Fatalf("写成之后复发日志里那一行删掉: 剩 %d 行", n)
	}

	after := f.boot(t)
	defer f.stop(t, after)
	if recurrence, state, lines := f.recurState(t); recurrence != 1 || state != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("复发写成一次: 次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
	}
}

// 补写之前这起事件已关闭（如按长时间没数据关掉）：不重开，日志行删掉，启动照常
func TestRecurrence_ReplayDoesNotReopenClosed(t *testing.T) {
	f := newRecurRestartFixture(t)
	blockedRecurrenceAtExit(t, f)
	closedAt := f.clock.Add(-5 * time.Minute)
	if err := f.db.AIOpsIncident.Resolve(context.Background(), "inc-1", closedAt, aiops.CloseReasonStale); err != nil {
		t.Fatal(err)
	}

	after := f.boot(t)
	if recurrence, state, lines := f.recurState(t); recurrence != 0 || state != string(aiops.StateStable) || lines != 0 {
		t.Fatalf("已关闭的不重开: 次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
	}
	if entry := after.sm.GetEntry("c1", apiSubject); entry != nil {
		t.Fatalf("已关闭的不放回状态机: %+v", entry)
	}
	if got := f.publishedKinds(); len(got) != 0 {
		t.Fatalf("不发变化: %v", got)
	}
	f.stop(t, after)
	if n := f.journalRows(t); n != 0 {
		t.Fatalf("没补的那一行也删掉: 剩 %d 行", n)
	}
}

// 启动时读不出复发日志：与读不出进行中的事件同一个规矩——重试，读到了照常补写；一直读不出启动失败（不带着少了复发的状态评估）
func TestRecurrence_JournalUnreadableAtStart(t *testing.T) {
	t.Run("失败一次之后读到", func(t *testing.T) {
		f := newRecurRestartFixture(t)
		blockedRecurrenceAtExit(t, f)
		f.wrapJournal = func(j database.RecurrenceJournal) database.RecurrenceJournal {
			return &failingJournal{RecurrenceJournal: j, listFails: 1}
		}
		after := f.boot(t)
		defer f.stop(t, after)
		if recurrence, state, lines := f.recurState(t); recurrence != 1 || state != string(aiops.StateWarning) || lines != 1 {
			t.Fatalf("重试后补写: 次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
		}
	})
	t.Run("一直读不出", func(t *testing.T) {
		f := newRecurRestartFixture(t)
		blockedRecurrenceAtExit(t, f)
		f.wrapJournal = func(j database.RecurrenceJournal) database.RecurrenceJournal {
			return &failingJournal{RecurrenceJournal: j, listFails: -1}
		}
		if _, err := f.tryBoot(t); !errors.Is(err, errJournalUnreadable) {
			t.Fatalf("一直读不出复发日志时启动失败、带上原因: %v", err)
		}
		if n := f.journalRows(t); n != 1 {
			t.Fatalf("没补的留着下次再补: %d 行", n)
		}
	})
}

// 启动时主库写锁还被占着（补写写不进）：重试；放开了就补上，一直占着启动失败、日志行留着
func TestRecurrence_ReplayBlockedAtStart(t *testing.T) {
	t.Run("第一次重试前放开", func(t *testing.T) {
		f := newRecurRestartFixture(t)
		blockedRecurrenceAtExit(t, f)
		release := lockRecurrenceWrite(t, f.db.Conn)
		f.retried = func(attempt int) {
			if attempt == 1 {
				release()
			}
		}
		after := f.boot(t)
		defer f.stop(t, after)
		if recurrence, state, lines := f.recurState(t); recurrence != 1 || state != string(aiops.StateWarning) || lines != 1 {
			t.Fatalf("放开后补写一次: 次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
		}
	})
	t.Run("一直占着", func(t *testing.T) {
		f := newRecurRestartFixture(t)
		blockedRecurrenceAtExit(t, f)
		release := lockRecurrenceWrite(t, f.db.Conn)
		defer release()
		_, err := f.tryBoot(t)
		if err == nil || !database.IsTransientWriteError(err) {
			t.Fatalf("一直写不进时启动失败、带上写库的错误: %v", err)
		}
		if n := f.journalRows(t); n != 1 {
			t.Fatalf("没补的留着下次再补: %d 行", n)
		}
	})
}
