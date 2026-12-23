package toolbase

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel/metric"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/ai/untrusted"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/testtools"
)

var log = logger.Module("AI-ToolBase")

// Options 底座的可选项
type Options struct {
	// ContentRetention 内容档原文的保留期（读回时判「已过保留期」；清理由保留期任务做）；<= 0 = 不过期
	ContentRetention time.Duration
	// Now 取当前时刻（测试替换）；nil = time.Now
	Now func() time.Time
	// Meter 记出口遮挡计数的指标（测试替换）；nil = 全局的 OpenTelemetry（经 Master 的指标导出）
	Meter metric.Meter
	// TestTools 测试工具名单：通道表里标了藏的通道上，结果里名单命名空间的对象与来源命中的事件不交出（hidden.go）；空 = 不藏
	TestTools testtools.List
}

// toolBase Base 的实现：只持有注册表、审计出口与读回规则
type toolBase struct {
	reg    *toolkit.Registry
	audit  AuditSink
	view   ViewPolicy
	now    func() time.Time
	egress egressCounter
	hidden testtools.List
}

// NewToolBase 建工具底座。reg 在装配期注册完工具（之后只读）；audit 为 nil 时不能建（审计是固定流程的一步）
func NewToolBase(reg *toolkit.Registry, audit AuditSink, opts Options) (Base, error) {
	if reg == nil || audit == nil {
		return nil, fmt.Errorf("工具底座缺少注册表或审计出口")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &toolBase{reg: reg, audit: audit, view: ViewPolicy{ContentRetention: opts.ContentRetention}, now: now,
		egress: newEgressCounter(opts.Meter), hidden: opts.TestTools}, nil
}

// Definitions 见 Base
func (b *toolBase) Definitions(c Caller) []llm.ToolDefinition {
	p := policyOf(c.Channel)
	tools, offered := b.offeredTo(c, p)
	var defs []llm.ToolDefinition
	for _, t := range tools {
		// 说明里引用的别的工具按这份清单点名；超过上限的用法从枚举里去掉、说明末尾写明这里拿不到什么（只取决于通道与清单，逐字稳定）
		defs = append(defs, t.DefinitionFor(p.ceiling, offered))
	}
	return defs
}

// offeredTo 这个调用方的工具清单（按注册顺序）与「清单上有没有某个工具」：说明与结果里点名别的工具都按它
func (b *toolBase) offeredTo(c Caller, p channelPolicy) ([]*toolkit.Tool, func(string) bool) {
	if c.Allow == nil {
		return nil, nil
	}
	var tools []*toolkit.Tool
	names := map[string]bool{}
	for _, t := range b.reg.Tools() {
		if c.lists(t.Name()) && b.offered(t, p, c.Allow) {
			tools = append(tools, t)
			names[t.Name()] = true
		}
	}
	return tools, func(name string) bool { return names[name] }
}

// offered 这个通道上给不给这个工具：效果放行、看得见、至少一种用法不超过上限
func (b *toolBase) offered(t *toolkit.Tool, p channelPolicy, allow toolkit.PermissionCheck) bool {
	if t.Effect() != toolkit.EffectRead && !p.writes {
		return false
	}
	if !t.VisibleTo(allow) {
		return false
	}
	for _, c := range t.Cases() {
		if c.Access.Sensitivity <= p.ceiling {
			return true
		}
	}
	return false
}

// Invoke 见 Base（固定流程：① 权限 ② 敏感上限 ③ 执行 ④ 兜底遮挡 ⑤ 审计 ⑥ 留存策略）
func (b *toolBase) Invoke(ctx context.Context, c Caller, call Call) (*Result, error) {
	started := b.now()
	p := policyOf(c.Channel)
	rec := AuditRecord{Started: started}
	finish := func(res *Result, err error, s toolkit.Sensitivity, denied bool) (*Result, error) {
		rec.Code = FailureCode(err)
		rec.Duration = b.now().Sub(started)
		if audited(p, s, denied) {
			b.writeAudit(ctx, c, call, rec)
		}
		return res, err
	}

	tool, ok := b.reg.Lookup(call.Name)
	if !ok || (tool.Effect() != toolkit.EffectRead && !p.writes) || !c.lists(call.Name) {
		// 这个通道不放行的写工具、调用方允许名单外的工具按没注册拒绝（清单里本来就没有）
		return finish(nil, fmt.Errorf("%w：%s", toolkit.ErrUnknownTool, call.Name), 0, false)
	}
	if c.Allow == nil {
		return finish(nil, fmt.Errorf("%w：未提供调用者权限，拒绝调用 %s", toolkit.ErrPermissionDenied, call.Name), 0, true)
	}
	// ① 权限：校验参数、命中用法、按调用者当前的权限判
	resolved, err := tool.Resolve([]byte(call.Params))
	if err != nil {
		return finish(nil, err, 0, false)
	}
	access, label := resolved.Case.Access, resolved.Case.Label
	rec.Access, rec.Label = &access, label
	if len(resolved.Refs) > 0 {
		rec.Target = &resolved.Refs[0]
	}
	if access.Permission != toolkit.PermNone && !c.Allow(access.Permission) {
		return finish(nil, fmt.Errorf("%w：调用 %s 需要 %s", toolkit.ErrPermissionDenied, call.Name, access.Permission), access.Sensitivity, true)
	}
	// ② 敏感上限：档超过通道的上限不执行（权限在前：没权限的报权限不足，有权限的才报不交给 AI）
	if access.Sensitivity > p.ceiling {
		w := Withheld{Reason: WithheldCeiling, Label: label, ViewAt: viewAtOf(resolved.ViewAt)}
		return finish(nil, &WithheldError{Withheld: w, Access: access, Instead: resolved.Case.Instead}, access.Sensitivity, true)
	}
	// ③ 执行：ctx 带上替谁做（经 Agent 的指令按它填下发者）与这个通道要藏的名单
	inv := invocationOf(c, p, b.hidden)
	_, inv.Offered = b.offeredTo(c, p)
	// 点名查名单里的对象：与查不到同样的回答（权限与上限照常在前判，回答与真的不存在无从区分）；
	// 读数据时就去掉名单行的工具由它自己按查不到回答
	if r, ok := namedHidden(resolved.Refs, inv.Hidden); ok && !resolved.ReadsWithoutHidden {
		return finish(nil, hiddenObjectError(r), access.Sensitivity, false)
	}
	out, err := resolved.Run(toolkit.WithInvocation(ctx, inv), call.ClusterID)
	if ids := inv.CommandIDs(); len(ids) > 0 {
		rec.CommandID = ids[0]
	}
	rec.Includes = inv.Included()
	if err != nil {
		// ④ 兜底：失败的说明同样交给模型 / 客户端
		err, rec.Redactions = scrubError(err)
		b.egress.record(ctx, c.Channel, call.Name, rec.Redactions)
		return finish(nil, err, access.Sensitivity, false)
	}
	// 名单里的条目与命中的注解从结果里去掉；结果本身就是名单里的对象时按查不到回答
	out, hidden, whole := toolkit.HideTestTools(out, inv.Hidden)
	if whole {
		return finish(nil, fmt.Errorf("%w：%s", toolkit.ErrNotFound, call.Name), access.Sensitivity, false)
	}
	if !hidden.IsZero() {
		inv.RecordNarrowed(hidden)
	}
	res := &Result{ForModel: out, Refs: resolved.Refs, Access: access, Label: label, Narrowed: inv.Narrowed(),
		Keep: retentionFor(p, access.Sensitivity, label, b.view.ContentRetention)}
	// 带图的结果：图给页面，模型只拿到那一句
	if forModel, fig, ok := toolkit.SplitFigure(out); ok {
		res.ForModel, res.Figure = forModel, fig
	}
	// 只记下读了什么的结果：模型拿全文，步骤只存那一句
	if forModel, record, ok := toolkit.SplitRecord(out); ok {
		res.ForModel = forModel
		res.Record, _ = outgoing(record)
	}
	// 有一部分只交给同步等待方的结果：库里存去掉那一部分的一份
	if forModel, stored, ok := toolkit.SplitStored(out); ok {
		res.ForModel = forModel
		res.ToStore, _ = outgoing(stored)
	}
	// ④ 兜底：看不见的字符换成占位、太长的一行截断；公认的凭据形状就地换成占位、只计数
	// （⛔ 不据此改变流程；存库、流给页面的也是换过的这一份）
	res.ForModel, res.Redactions = outgoing(res.ForModel)
	rec.Redactions = res.Redactions
	// 时间换到这一次会话的时区、带偏移：模型不再自己换算（截断之前换，免得截在半个时间上）
	if c.TimeZone != nil {
		res.ForModel = modeltime.Localize(res.ForModel, c.TimeZone)
		if res.ToStore != "" {
			res.ToStore = modeltime.Localize(res.ToStore, c.TimeZone)
		}
	}
	b.egress.record(ctx, c.Channel, call.Name, res.Redactions)
	rec.ResultChars = utf8.RuneCountInString(res.ForModel)
	if c.ResultLimit > 0 && rec.ResultChars > c.ResultLimit {
		res.ForModel, res.Truncated = truncate.Runes(res.ForModel, c.ResultLimit, "…(已截断)"), true
		if res.ToStore != "" {
			res.ToStore = truncate.Runes(res.ToStore, c.ResultLimit, "…(已截断)")
		}
	}
	// ⑤ 审计（⛔ 不记工具输出）⑥ 留存策略随结果交回
	return finish(res, nil, access.Sensitivity, false)
}

// outgoing 交出去的文本过兜底：先去掉看不见的字符（夹在中间会让凭据的形状认不出），再换凭据，最后截太长的一行（先截会留下半截凭据）
func outgoing(text string) (string, []scrub.Count) {
	out, counts := scrub.Text(untrusted.HideInvisible(text))
	return untrusted.CutLongLines(out), counts
}

// viewAtOf 工具给的「到资源页查看」→ 随结果下发的形状
func viewAtOf(t *toolkit.ViewTarget) *model.AIToolViewAt {
	if t == nil {
		return nil
	}
	return &model.AIToolViewAt{Kind: t.Kind, Namespace: t.Namespace, Name: t.Name}
}

// writeAudit 写审计失败只记日志，不改变调用结果；调用方断开也要记下
func (b *toolBase) writeAudit(ctx context.Context, c Caller, call Call, rec AuditRecord) {
	if err := b.audit.Create(context.WithoutCancel(ctx), AuditEntry(c, call, rec)); err != nil {
		log.Warn("写审计失败", "tool", call.Name, "channel", c.Channel, "user_id", c.Actor.UserID, logger.KeyActor, c.Actor.Name, "err", err)
	}
}

// View 见 Base
func (b *toolBase) View(stored Stored, allow toolkit.PermissionCheck, now time.Time) Stored {
	return b.view.View(stored, allow, now)
}
