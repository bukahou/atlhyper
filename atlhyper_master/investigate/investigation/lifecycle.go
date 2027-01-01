// atlhyper_master_v2/aiops/enricher/lifecycle.go
// 主控停止时的统一关闭：后台触发、摘要、深度分析（人点的、自动带出的、组员加入后的重查）共用一个生命周期
package investigation

import (
	"context"
	"errors"
	"sync"
	"time"
)

// defaultStopWait 停止时等进行中的调查退出的上限：主控之后还要停方案服务、关库，不能一直等。
// 不理会取消的依赖强停不了；超过上限后它迟到的结果在保存报告与交建议之前再查一次已停止，不写
const defaultStopWait = 5 * time.Second

// errStopping 主控正在停止：调查被打断或迟到的结果不再保存（不算调查失败，不记「没有完成」）
var errStopping = errors.New("主控正在停止，调查不再保存")

// lifecycle Enricher 的生命周期
type lifecycle struct {
	ctx    context.Context
	cancel context.CancelFunc
	// mu 守着 stopped：停止与「开始一次深度分析」「决定保存」互斥，停止之后不再有新的开始与保存
	mu      sync.Mutex
	stopped bool
	// runs 进行中的深度分析与组员加入后的重查判断（协程）
	runs sync.WaitGroup
}

func newLifecycle() lifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return lifecycle{ctx: ctx, cancel: cancel}
}

// lifetime 调查的上下文从它派生，停止时一起取消；测试里按零值拼出来的 Enricher 没有生命周期，按不取消
func (e *Enricher) lifetime() context.Context {
	if e.life.ctx == nil {
		return context.Background()
	}
	return e.life.ctx
}

// stopping 是否已经开始停止
func (e *Enricher) stopping() bool {
	e.life.mu.Lock()
	defer e.life.mu.Unlock()
	return e.life.stopped
}

// beginRun 登记一个后台协程开始（深度分析、组员加入后的重查判断），结束时由它自己 runs.Done；已停止时返回 false（不开始）
func (e *Enricher) beginRun() bool {
	e.life.mu.Lock()
	defer e.life.mu.Unlock()
	if e.life.stopped {
		return false
	}
	e.life.runs.Add(1)
	return true
}

// Stop 统一关闭：先关入口（不再接后台触发与深度分析），再取消进行中的（模型调用、取证随之返回），
// 排着还没开始的摘要直接了结（不调模型），然后等它们退出，最多等 stopWait。可重复调用。
// 停机打断的调查不记「没有完成」：重启后接着定（ResumeAutoInvestigations）时按没做的再查
func (e *Enricher) Stop() {
	e.life.mu.Lock()
	if e.life.stopped {
		e.life.mu.Unlock()
		return
	}
	e.life.stopped = true
	e.life.mu.Unlock()
	if e.bgTrigger != nil {
		e.bgTrigger.Stop() // 先关后台触发的入队，再取消
	}
	if e.life.cancel != nil {
		e.life.cancel()
	}
	done := make(chan struct{})
	go func() {
		e.life.runs.Wait()
		if e.bgTrigger != nil {
			e.bgTrigger.waitStopped()
		}
		close(done)
	}()
	wait := e.stopWait
	if wait <= 0 {
		wait = defaultStopWait
	}
	select {
	case <-done:
	case <-time.After(wait):
		log.Warn("停止时还有调查没退出（依赖没有响应取消），不再等；它迟到的结果不会保存", "waited", wait.String())
	}
}

// saveUnlessStopping 保存调查结果（报告、作废旧方案、建新方案作为一整步）之前再查一次已停止：已停止返回 errStopping，什么都不写。
// 决定保存之后用不随停止取消的上下文（限时 recordTimeout）做完这一整步：停止在中途到来时不会只存了报告、没建方案；
// Stop 在关方案服务与库之前等它做完（最多 stopWait）
func (e *Enricher) saveUnlessStopping(ctx context.Context, save func(ctx context.Context) error) error {
	e.life.mu.Lock()
	if e.life.stopped {
		e.life.mu.Unlock()
		return errStopping
	}
	e.life.runs.Add(1)
	e.life.mu.Unlock()
	defer e.life.runs.Done()
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	return save(saveCtx)
}
