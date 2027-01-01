// Package expected 判断一起中断是不是计划内的。
//
// 计划内 = 事先就知道会断：发布的策略只能停旧起新（rollout.go）、人设好的维护时段（window.go）、先封锁再下线的节点（cordon.go）。每种来源实现一份 Source，跑同一组契约测试
// （contract_test.go）；引擎只认 Judge（几种来源合起来的 Judges）。判断出错、读不到数据、拿不准，一律当正常故障。
package expected

import (
	"context"
	"errors"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Judge 判断与复查（引擎只认它）
type Judge interface {
	// Expect 要开的这一起是不是计划内的；不是为 nil。数据还没到、现在说不准时返回 aiops.ErrInterruptionNotReady
	Expect(ctx context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error)
	// Review 已经按计划内记下的一起，这一刻该继续、可以关、还是转成正常故障
	Review(ctx context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview
}

// Source 一种来源；Review 只会收到自己给出的（Kind 相同）
type Source interface {
	Judge
	// Kind 自己给出的中断是哪一种（aiops.ExpectedKind*）
	Kind() string
}

// Judges 几种来源合起来：依次问，第一个认的算；复查交给当初认的那一种
type Judges []Source

// Expect 有一种来源认就算计划内；都不认、但有来源还说不准时返回 ErrInterruptionNotReady；读失败的来源不挡别的来源，都不认时把它的错误带出去
func (js Judges) Expect(ctx context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	var failed, notReady error
	for _, j := range js {
		e, err := j.Expect(ctx, q)
		switch {
		case errors.Is(err, aiops.ErrInterruptionNotReady):
			notReady = err
		case err != nil:
			failed = err
		case e != nil:
			return e, nil
		}
	}
	if notReady != nil {
		return nil, notReady
	}
	return nil, failed
}

// Review 交给当初认的那一种来源；那种来源已经没有了（换过版本）时认不出，转成正常故障
func (js Judges) Review(ctx context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	for _, j := range js {
		if j.Kind() == e.Kind {
			return j.Review(ctx, e, q)
		}
	}
	return overdue(aiops.OverdueCannotTell)
}

func overdue(reason string) aiops.InterruptionReview {
	return aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: reason}
}
