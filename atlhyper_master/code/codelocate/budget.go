package codelocate

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"AtlHyper/atlhyper_master/code/codehost"
)

// 一次调查（一次深度分析、一次复盘起草、对话里的一轮提问）里读代码的上限：代码工具合计调用几次、对代码托管实际发几次请求（缓存命中不算）。
// 与每次请求自己的上限（打开一种错误的代码位置 errorCodeCallBudget、片段与提交 readCallBudget、修改历史 historyCallBudget）是套着的：
// 调查里的一次工具调用两层都记，哪一层先到都停
const (
	InvestigationCodeTools   = 30
	InvestigationGitHubCalls = 80
)

// ErrCodeBudgetExhausted 这一次调查读代码的次数用完了
var ErrCodeBudgetExhausted = errors.New("这一次调查读代码的次数用完了")

// InvestigationBudget 一次调查里各次代码工具共用的上限
type InvestigationBudget struct {
	tools  atomic.Int32
	github *codehost.CallBudget
}

// NewInvestigationBudget 一次调查开始时建一份
func NewInvestigationBudget() *InvestigationBudget {
	return &InvestigationBudget{github: codehost.NewCallBudget(InvestigationGitHubCalls)}
}

// TakeTool 记一次代码工具调用；超了上限时不算这一次、返回 ErrCodeBudgetExhausted
func (b *InvestigationBudget) TakeTool() error {
	if b.tools.Add(1) > InvestigationCodeTools {
		b.tools.Add(-1)
		return fmt.Errorf("%w：代码工具已调用 %d 次（一次调查最多 %d 次）", ErrCodeBudgetExhausted, InvestigationCodeTools, InvestigationCodeTools)
	}
	if b.github.Exhausted() {
		return fmt.Errorf("%w：已向代码托管发了 %d 次请求（一次调查最多 %d 次）", ErrCodeBudgetExhausted, InvestigationGitHubCalls, InvestigationGitHubCalls)
	}
	return nil
}

// Context 把对代码托管的请求上限放进这一次工具调用的 ctx
func (b *InvestigationBudget) Context(ctx context.Context) context.Context {
	return codehost.WithSharedBudget(ctx, b.github)
}

// HostExhausted 对代码托管的请求用完了（工具调用中途用完时，按它把托管返回的「次数用完」说成调查的上限到了）
func (b *InvestigationBudget) HostExhausted() bool { return b.github.Exhausted() }
