package investigation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 调查上下文「代码位置」一节：挂在这起事件上的错误（最主要的前几种）由后端先对到代码（不调模型、⛔ 不放代码内容）
const (
	codeErrorGroups = 2 // 最多对几种错误
	// codeContextTTL 定位到了的，同一起事件这么久之内再组装用同一份（不重复调 GitHub）。
	// 没有错误、没读到、一种都没定位成的不留：事件刚建立时还没有错误，过两分钟的深度分析要重新取。
	// 于是后台摘要写着「没有」时，深度分析看到的可以更新；摘要已经定位到的，深度分析看到的是同一份。
	// 存进报告的新旧判断取深度分析自己看到的那一份（reportCodeFor），两者总是一致
	codeContextTTL = 10 * time.Minute
)

// CodeLocator 一种错误的代码位置与新旧判断（codelocate.Locator 满足）
type CodeLocator interface {
	LocateError(ctx context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error)
}

// IncidentErrorReader 一起事件挂着哪几种错误（errorgroups.Service 满足；事件页的链路证据用同一处）
type IncidentErrorReader interface {
	ErrorsOfIncident(ctx context.Context, q errorgroups.IncidentErrorsQuery) (*errorgroups.IncidentErrors, error)
}

// SetCodeLocations 接上定位到代码：调查与复盘的上下文多「代码位置」一节，交报告时核对代码位置（host 为 nil = 不核对路径与行）
func (e *Enricher) SetCodeLocations(locator CodeLocator, errs IncidentErrorReader, host codehost.CodeHost) {
	e.code = &codeContext{locator: locator, errs: errs, host: host, cache: map[string]codeCacheEntry{}, now: time.Now}
}

// codeFinding 一种错误对到代码的结果
type codeFinding struct {
	fingerprint, namespace, service, environment string
	view                                         *model.ErrorCodeView
	locatedAt                                    time.Time
	failed                                       bool // 定位接口本身出错（不是「定位不到」）
}

// codeEvidence 这一节的原始结果；没接上定位到代码时为 nil（这一节不出现）
type codeEvidence struct {
	// denied 读这一节要的权限不够（code.read 与 traces.read）
	denied   bool
	findings []codeFinding
	// listFailed 找挂在事件上的错误时读失败了
	listFailed bool
	// incomplete 一种都没认出来，但错误种类太多只取到一部分：⛔ 不说成没有
	incomplete bool
}

type codeCacheEntry struct {
	at time.Time
	ev *codeEvidence
}

type codeContext struct {
	locator CodeLocator
	errs    IncidentErrorReader
	host    codehost.CodeHost
	mu      sync.Mutex
	cache   map[string]codeCacheEntry
	now     func() time.Time
}

// collectCode 挂在这起事件上的错误（errorgroups.ErrorsOfIncident，最主要的在前）取前 codeErrorGroups 种，各对到代码
func (e *Enricher) collectCode(ctx context.Context, q errorgroups.IncidentErrorsQuery) *codeEvidence {
	c := e.code
	if c == nil {
		return nil
	}
	allow := e.analysisAllow
	if allow == nil || !allow(toolkit.PermCodeRead) || !allow(toolkit.PermTracesRead) {
		return &codeEvidence{denied: true}
	}
	key := q.ClusterID + "/" + q.IncidentID
	c.mu.Lock()
	if hit, ok := c.cache[key]; ok && c.now().Sub(hit.at) < codeContextTTL {
		c.mu.Unlock()
		return hit.ev
	}
	c.mu.Unlock()

	ev := &codeEvidence{}
	attached, err := c.errs.ErrorsOfIncident(ctx, q)
	if err != nil {
		log.Warn("找挂在事件上的错误失败，代码位置一节写明没读到", "incident", q.IncidentID, "err", err)
		ev.listFailed = true
		return ev
	}
	ev.incomplete = attached.Truncated && len(attached.Items) == 0
	for _, g := range attached.Items[:min(len(attached.Items), codeErrorGroups)] {
		ev.findings = append(ev.findings, c.locate(ctx, q.ClusterID, g, attached.From, attached.To))
	}
	if !slices.ContainsFunc(ev.findings, func(f codeFinding) bool { return !f.failed && f.view != nil }) {
		return ev
	}
	c.mu.Lock()
	c.cache[key] = codeCacheEntry{at: c.now(), ev: ev}
	for k, v := range c.cache { // 顺手清过期的
		if c.now().Sub(v.at) >= codeContextTTL {
			delete(c.cache, k)
		}
	}
	c.mu.Unlock()
	return ev
}

// incidentErrorsQuery 按事件的主体、成员、信号与时间段（复发过的取这一轮）找挂在它上面的错误
func (e *Enricher) incidentErrorsQuery(ev *incidentEvidence, signals []*database.AIOpsIncidentSignal, now time.Time) errorgroups.IncidentErrorsQuery {
	q := errorgroups.IncidentErrorsQuery{ClusterID: ev.incident.ClusterID, IncidentID: ev.incident.ID, Subject: ev.incident.Subject,
		Watched: conditionFingerprint(ev.conditionTarget), Hidden: e.contextHidden(ev.incident)}
	q.From, q.To = eventWindow(ev.incident, ev.timeline, now)
	for _, m := range ev.entities {
		q.Members = append(q.Members, m.EntityKey)
	}
	for _, s := range signals {
		q.Signals = append(q.Signals, aiops.MemberSignal{EntityKey: s.EntityKey, Metric: s.Metric, FirstSeen: s.FirstSeen, LastSeen: s.LastSeen, Hits: s.Hits, MaxScore: s.MaxScore})
	}
	return q
}

func (c *codeContext) locate(ctx context.Context, clusterID string, g model.ErrorGroupItem, from, to time.Time) codeFinding {
	f := codeFinding{fingerprint: g.Fingerprint, namespace: g.Namespace, service: g.Service, environment: g.Environment, locatedAt: c.now()}
	v, err := c.locator.LocateError(ctx, codelocate.ErrorQuery{ClusterID: clusterID, Fingerprint: g.Fingerprint, From: from, To: to, CanReadContent: true})
	if err != nil {
		log.Warn("事件上下文里定位错误失败", "fingerprint", g.Fingerprint, "err", err)
		f.failed = true
		return f
	}
	f.view = v
	return f
}

// conditionFingerprint 告警条件盯的那一种错误；不是时为空串
func conditionFingerprint(t *model.ConditionTargetView) string {
	if t == nil || t.Kind != model.ConditionTargetErrorGroup {
		return ""
	}
	return t.Name
}

// signalsUnread 事件的异常信号没读到：没认出错误时改成「没读到」（没认出来的那一份不在缓存里，改它不影响别处）
func (ev *codeEvidence) signalsUnread() {
	if ev != nil && !ev.denied && len(ev.findings) == 0 {
		ev.listFailed = true
	}
}

// render 「代码位置（后端定位）」一节的正文；没接上时为空串（这一节不出现）
func (ev *codeEvidence) render(loc *time.Location) string {
	switch {
	case ev == nil:
		return ""
	case ev.denied:
		return "读代码位置要读代码与读调用栈的权限，这一次的调查没有，这一节不给。"
	case ev.listFailed:
		return "没读到挂在这起事件上的错误（读错误分组失败），代码位置不知道。"
	case ev.incomplete:
		return "没读全这段时间的错误（种类太多，只取到一部分），取到的里面没有挂在这起事件上的，代码位置不知道。"
	case len(ev.findings) == 0:
		return "这起事件这段时间没有挂在它上面的错误，没有可对到代码的。"
	}
	var b strings.Builder
	for i, f := range ev.findings {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "- 服务 %s 的一种错误（指纹 %s）：", strings.Trim(f.namespace+"/"+f.service, "/"), f.fingerprint)
		if f.failed || f.view == nil {
			b.WriteString("\n  定位失败（后端出错），不知道代码位置")
			continue
		}
		for _, line := range codelocate.DescribeForModel(f.view, loc) {
			b.WriteString("\n  " + line)
		}
	}
	return b.String()
}

// primaryOrigin 交报告时存进报告的那一份新旧判断：第一种定位到了的错误（条件盯的那一种、或最主要的）；都没定位到时取第一种
func (ev *codeEvidence) primaryOrigin() *model.InvestigationCodeOrigin {
	if ev == nil {
		return nil
	}
	var pick *codeFinding
	for i := range ev.findings {
		f := &ev.findings[i]
		if f.view == nil {
			continue
		}
		if pick == nil {
			pick = f
		}
		if f.view.Primary != nil || len(f.view.Candidates) > 0 {
			pick = f
			break
		}
	}
	if pick == nil {
		return nil
	}
	return &model.InvestigationCodeOrigin{Fingerprint: pick.fingerprint, Namespace: pick.namespace, Service: pick.service, Environment: pick.environment,
		LocatedAt: database.Stamp(pick.locatedAt), Source: pick.view.Source, Primary: pick.view.Primary, Origin: pick.view.Origin}
}

// seen 上下文里后端定位用到的仓库与提交（交报告时代码位置可以引用它们）
func (ev *codeEvidence) seen() [][2]string {
	if ev == nil {
		return nil
	}
	var out [][2]string
	for _, f := range ev.findings {
		if f.view != nil && f.view.Source.Repo != "" && f.view.Source.Revision != "" && !hiddenRepo(f.view) {
			out = append(out, [2]string{f.view.Source.Repo, f.view.Source.Revision})
		}
	}
	return out
}

func hiddenRepo(v *model.ErrorCodeView) bool {
	for _, r := range v.Reasons {
		if r == model.CodeLocRepoNotReadable {
			return true
		}
	}
	return false
}

// reportCodeFor 一次深度分析：建这一次的 Run（读代码的工具与交报告共用），先记下上下文里后端定位用的仓库与提交
func (e *Enricher) reportCodeFor(ev *incidentEvidence) (*toolkit.Run, report.ReportCode) {
	run := toolkit.NewRun()
	seen := aitools.SeenCodeIn(run)
	for _, ref := range ev.code.seen() {
		seen.Add(ref[0], ref[1])
	}
	c := report.ReportCode{Seen: seen, Origin: ev.code.primaryOrigin()}
	if e.code != nil {
		c.Host = e.code.host
	}
	return run, c
}
