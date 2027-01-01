package expected

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// judgeContract 每种来源都要满足的约定；新增一种来源时在它自己的测试里再调一次 runJudgeContract
type judgeContract struct {
	judge  Source
	broken Source // 同一种来源，但它要读的数据读不出来；nil = 它只看内存，没有读不出来这回事
	// planned 计划内的一次中断（还断着、没到截止时刻）；unplanned 同一个对象、不在计划内的时刻断的
	planned, unplanned aiops.InterruptionQuery
}

func runJudgeContract(t *testing.T, c judgeContract) {
	t.Helper()
	ctx := context.Background()

	e, err := c.judge.Expect(ctx, c.planned)
	if err != nil || e == nil {
		t.Fatalf("计划内的中断应当认出来，得到 %v, %v", e, err)
	}
	if e.Kind != c.judge.Kind() || e.Ref == "" || e.Label == "" || !e.Until.After(c.planned.Now) {
		t.Errorf("种类、编号、名字、截止时刻（晚于现在）都要给，得到 %+v", e)
	}
	if got, err := c.judge.Expect(ctx, c.unplanned); got != nil || err != nil {
		t.Errorf("不在计划内的不该认，得到 %+v, %v", got, err)
	}
	if c.broken == nil {
		c.broken = c.judge
	} else if got, err := c.broken.Expect(ctx, c.planned); got != nil || err == nil {
		t.Errorf("数据读不出来时要返回错误、不能认成计划内，得到 %+v, %v", got, err)
	}

	verdict := func(j Judge, state aiops.InterruptionState, now time.Time) aiops.InterruptionReview {
		q := with(c.planned, state)
		q.Now = now
		return j.Review(ctx, *e, q)
	}
	before, after := e.Until.Add(-time.Second), e.Until.Add(time.Second)
	if r := verdict(c.judge, aiops.InterruptionDown, before); r.Verdict != aiops.InterruptionHold {
		t.Errorf("没到截止时刻、还断着：继续按计划内，得到 %+v", r)
	}
	if r := verdict(c.judge, aiops.InterruptionDown, after); r.Verdict != aiops.InterruptionOverdue || r.Reason == "" {
		t.Errorf("过了截止时刻还断着：转成正常故障并给出原因，得到 %+v", r)
	}
	if r := verdict(c.judge, aiops.InterruptionUp, after); r.Verdict != aiops.InterruptionClosable {
		t.Errorf("过了截止时刻、已经恢复：可以关，得到 %+v", r)
	}
	if r := verdict(c.judge, aiops.InterruptionUnknown, after); r.Verdict != aiops.InterruptionHold {
		t.Errorf("过了截止时刻、这一轮没读到：不急着转，得到 %+v", r)
	}
	if r := verdict(c.judge, aiops.InterruptionUnknown, e.Until.Add(unknownGrace+time.Second)); r.Verdict != aiops.InterruptionOverdue {
		t.Errorf("一直没有读数：转成正常故障，得到 %+v", r)
	}
	if r := verdict(c.broken, aiops.InterruptionDown, before); r.Verdict != aiops.InterruptionHold {
		t.Errorf("数据读不出来、没到截止时刻：照旧，得到 %+v", r)
	}
	if r := verdict(c.broken, aiops.InterruptionDown, after); r.Verdict != aiops.InterruptionOverdue {
		t.Errorf("数据读不出来、过了截止时刻还断着：转成正常故障，得到 %+v", r)
	}
}

func TestWindowJudge_Contract(t *testing.T) {
	runJudgeContract(t, judgeContract{
		judge:     NewWindowJudge(windowList{list: []*database.MaintenanceWindow{mondayReboot}}),
		broken:    NewWindowJudge(windowList{err: errRead}),
		planned:   errorsRising(monday(7, 2), monday(7, 3)),
		unplanned: errorsRising(monday(6, 59), monday(7, 3)),
	})
}

func TestRolloutJudge_Contract(t *testing.T) {
	runJudgeContract(t, judgeContract{
		judge:     NewRolloutJudge(&fakeSnaps{snap: released(at(60))}, nil),
		broken:    NewRolloutJudge(&fakeSnaps{err: errRead}, nil),
		planned:   unreachable(at(-5), at(66)),
		unplanned: unreachable(at(-3600), at(66)),
	})
}

// 合起来的判断：一种来源读失败不挡另一种；都不认时把错误带出去；还说不准的优先于读失败
func TestJudges_Combine(t *testing.T) {
	ctx, q := context.Background(), unreachable(at(-5), at(66))
	good := NewRolloutJudge(&fakeSnaps{snap: released(at(60))}, nil)
	failing := NewRolloutJudge(&fakeSnaps{err: errRead}, nil)
	waiting := NewRolloutJudge(&fakeSnaps{}, nil)
	if e, err := (Judges{failing, good}).Expect(ctx, q); e == nil || err != nil {
		t.Errorf("前一种读失败时后一种照样能认，得到 %v, %v", e, err)
	}
	if e, err := (Judges{failing}).Expect(ctx, q); e != nil || err == nil {
		t.Errorf("都不认、有读失败的：把错误带出去，得到 %v, %v", e, err)
	}
	if _, err := (Judges{waiting, failing}).Expect(ctx, q); err != aiops.ErrInterruptionNotReady {
		t.Errorf("有来源还说不准时先等，得到 %v", err)
	}
	if r := (Judges{good}).Review(ctx, aiops.ExpectedInterruption{Kind: "gone", Until: at(600)}, q); r.Verdict != aiops.InterruptionOverdue {
		t.Errorf("当初认的那种来源没有了：转成正常故障，得到 %+v", r)
	}
}
