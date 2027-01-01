package toolkit

import (
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// Invocation 一次工具调用替谁做（由 investigate/ai/toolbase 放进 ctx）：经 Agent 下发的指令按它填下发者，
// 并把下发的指令编号记回来（审计用）。处理函数的签名不用改
type Invocation struct {
	UserID        int64  // 下发者：用户或服务账号的 id；AtlHyper 自己为 0
	Issuer        string // 随指令给 Agent、存进指令历史的下发者说明（toolbase 按固定格式拼好）
	HistorySource string // 指令历史里记的来源（ai / mcp）
	// Allow 调用者当前的权限、Ceiling 通道的敏感上限：字段级的内容（如错误样例）给不给按它俩判（FieldAllowed）
	Allow   PermissionCheck
	Ceiling Sensitivity
	// Offered 这个调用方的工具清单里有没有某个工具：结果里点名别的工具按它（MentionIn）；nil = 一个都没有
	Offered func(name string) bool
	// Hidden 这一次要藏的测试工具名单（通道不藏时为空）：经 Agent 的列表随指令带给 Agent，按名单查的工具据此去掉
	Hidden testtools.List
	// TimeZone 调用者的时区（对话 = 提问人的设备时区，分析 / 复盘 = 显示时区）：按自然日切的统计按它切；nil = UTC
	TimeZone *time.Location
	// Run 这一次调查里各次调用共用的东西（读代码的调用上限等）；nil = 入口没建，各次调用各算各的
	Run *Run

	mu         sync.Mutex
	commandIDs []string
	included   []string
	narrowed   command.Narrowing
}

type invocationKey struct{}

// WithInvocation 把这次调用替谁做放进 ctx
func WithInvocation(ctx context.Context, inv *Invocation) context.Context {
	return context.WithValue(ctx, invocationKey{}, inv)
}

// InvocationFrom 取出这次调用替谁做；没有时 ok = false（调用方 ⛔ 不得按「没有下发者」下发指令）
func InvocationFrom(ctx context.Context) (*Invocation, bool) {
	inv, ok := ctx.Value(invocationKey{}).(*Invocation)
	return inv, ok && inv != nil
}

// RecordCommand 记下这次调用下发的一条指令
func (i *Invocation) RecordCommand(id string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.commandIDs = append(i.commandIDs, id)
}

// CommandIDs 这次调用下发过的指令（按先后）
func (i *Invocation) CommandIDs() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.commandIDs)
}

// RecordIncluded 记下这次的结果除命中的用法之外还带了哪一类内容（用法的稳定键，如容器日志；审计写出来）
func (i *Invocation) RecordIncluded(label string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if !slices.Contains(i.included, label) {
		i.included = append(i.included, label)
	}
}

// Included 这次的结果另带了哪几类内容
func (i *Invocation) Included() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.included)
}

// RecordNarrowed 记下这次调用的结果按名单去掉了什么（经 Agent 的结果：Agent 报的与 Master 再收窄的合计）
func (i *Invocation) RecordNarrowed(n command.Narrowing) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.narrowed = i.narrowed.Add(n)
}

// Narrowed 这次调用的结果一共按名单去掉了什么
func (i *Invocation) Narrowed() command.Narrowing {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.narrowed
}

// FieldAllowed 结果里某一部分（字段级）能不能交出：调用者有这项权限，且它的档不超过通道的上限。
// ctx 里没有 Invocation 时一律不给（失败即关）
func FieldAllowed(ctx context.Context, a Access) bool {
	inv, ok := InvocationFrom(ctx)
	if !ok || inv.Allow == nil || !a.Sensitivity.Valid() || a.Sensitivity > inv.Ceiling {
		return false
	}
	return a.Permission == PermNone || inv.Allow(a.Permission)
}
