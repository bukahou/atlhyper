package enricher

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
)

// 调查上下文「代码位置」一节：挂在这起事件上的错误（按次数取前几种）由后端先对到代码（不调模型、⛔ 不放代码内容）
const (
	codeErrorGroups = 2                  // 最多对几种错误
	codeErrorsSpan  = 7 * 24 * time.Hour // 找错误的时间段最长（与错误页同一个上限）
	codeContextTTL  = 10 * time.Minute   // 同一起事件这么久之内再组装用同一份（后台摘要与深度分析看到的一样，也不重复调 GitHub）
)

// CodeLocator 一种错误的代码位置与新旧判断（codelocate.Locator 满足）
type CodeLocator interface {
	LocateError(ctx context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error)
}

// ErrorGroupLister 这段时间的错误分组（errorgroups.Service 满足）
type ErrorGroupLister interface {
	List(ctx context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error)
}

// SetCodeLocations 接上定位到代码：调查与复盘的上下文多「代码位置」一节，交报告时核对代码位置（host 为 nil = 不核对路径与行）
func (e *Enricher) SetCodeLocations(locator CodeLocator, errs ErrorGroupLister, host codehost.CodeHost) {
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
}

type codeCacheEntry struct {
	at time.Time
	ev *codeEvidence
}

type codeContext struct {
	locator CodeLocator
	errs    ErrorGroupLister
	host    codehost.CodeHost
	mu      sync.Mutex
	cache   map[string]codeCacheEntry
	now     func() time.Time
}

// collectCode 挂在这起事件上的错误（错误分组记的事件编号是它的，加上告警条件盯的那一种），按次数取前 codeErrorGroups 种，各对到代码
func (e *Enricher) collectCode(ctx context.Context, inc *database.AIOpsIncident, from, to time.Time, target *model.ConditionTargetView) *codeEvidence {
	c := e.code
	if c == nil {
		return nil
	}
	allow := e.analysisAllow
	if allow == nil || !allow(toolkit.PermCodeRead) || !allow(toolkit.PermTracesRead) {
		return &codeEvidence{denied: true}
	}
	key := inc.ClusterID + "/" + inc.ID
	c.mu.Lock()
	if hit, ok := c.cache[key]; ok && c.now().Sub(hit.at) < codeContextTTL {
		c.mu.Unlock()
		return hit.ev
	}
	c.mu.Unlock()

	ev := &codeEvidence{}
	if to.Sub(from) > codeErrorsSpan {
		from = to.Add(-codeErrorsSpan)
	}
	list, err := c.errs.List(ctx, errorgroups.ListQuery{ClusterID: inc.ClusterID, From: from, To: to, Hidden: e.contextHidden(inc)})
	if err != nil {
		log.Warn("找挂在事件上的错误失败，代码位置一节写明没读到", "incident", inc.ID, "err", err)
		ev.listFailed = true
	} else {
		for _, g := range pickCodeGroups(list.Items, inc.ID, conditionFingerprint(target)) {
			ev.findings = append(ev.findings, c.locate(ctx, inc.ClusterID, g, from, to))
		}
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

// pickCodeGroups 条件盯的那一种在前，其余挂在这起事件上的按次数从多到少，最多 codeErrorGroups 种
func pickCodeGroups(items []model.ErrorGroupItem, incidentID, watched string) []model.ErrorGroupItem {
	var first, rest []model.ErrorGroupItem
	for _, g := range items {
		switch {
		case watched != "" && g.Fingerprint == watched:
			first = append(first, g)
		case g.IncidentID == incidentID:
			rest = append(rest, g)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].Count > rest[j].Count })
	out := append(first, rest...)
	return out[:min(len(out), codeErrorGroups)]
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

// primaryOrigin 交报告时存进报告的那一份新旧判断：第一种定位到了的错误（条件盯的那一种、或次数最多的）；都没定位到时取第一种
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
