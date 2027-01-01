package sloview

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// 读数纳入了哪几个后端：计算规则不变（某个后端这一档没有请求时按出现的后端合起来算，见 windowCounts），
// 这里只说明算进了谁、没算进的为什么没有、读数是不是整个入口的。
// 原因靠 Agent 带的样本情况（SLOWindowData.Coverage）分：有样本没请求 = 零流量，一个样本都没有 = 没采到；
// 旧版 Agent 不带时不知道是哪一种，整条为 null，⛔ 不当成都在

// domainKeys 入口背后应有的后端（路由映射里这个域名的后端；与入口读数合并的是同一组）
func domainKeys(d *model.DomainSLOResponseV2) []string {
	keys := make([]string, 0, len(d.Services))
	for _, s := range d.Services {
		keys = append(keys, s.ServiceKey)
	}
	return keys
}

// coverageFor 这个入口一档窗口的读数纳入了谁（backendCoverage），缺的后端带上它是哪个服务
func coverageFor(d *model.DomainSLOResponseV2, window string, win *slomodel.SLOWindowData, attributed map[string]bool) *model.SLOBackendCoverage {
	c := backendCoverage(window, win, domainKeys(d), attributed)
	if c == nil {
		return nil
	}
	for i := range c.Missing {
		m := &c.Missing[i]
		for _, s := range d.Services {
			if s.ServiceKey == m.ServiceKey {
				m.Namespace, m.ServiceName = s.Namespace, s.ServiceName
				break
			}
		}
	}
	return c
}

// attributedKeys 全部入口背后的后端（不在这里面的后端有请求也归不到任何域名）
func attributedKeys(domains []model.DomainSLOResponseV2) map[string]bool {
	out := map[string]bool{}
	for i := range domains {
		for _, k := range domainKeys(&domains[i]) {
			out[k] = true
		}
	}
	return out
}

// backendCoverage 一档窗口里这几个后端谁算进了读数；这一档没采到或 Agent 没带样本情况时为 nil
func backendCoverage(window string, win *slomodel.SLOWindowData, keys []string, attributed map[string]bool) *model.SLOBackendCoverage {
	if win == nil || win.Coverage == nil || len(keys) == 0 {
		return nil
	}
	requests := make(map[string]int64, len(win.Current))
	for _, ing := range win.Current {
		requests[ing.ServiceKey] += ing.TotalRequests
	}
	idle := make(map[string]bool, len(win.Coverage.IdleBackends))
	for _, k := range win.Coverage.IdleBackends {
		idle[k] = true
	}
	c := &model.SLOBackendCoverage{Window: window, Expected: len(keys), Missing: []model.SLOMissingBackend{}, Basis: model.SLOBasisAllBackends}
	for _, k := range keys {
		n, listed := requests[k]
		switch {
		case n > 0:
			c.Included++
		case listed || idle[k]: // 在 Current 里但请求数为 0（扣掉自己的探测后）也是有样本、没请求
			c.Missing = append(c.Missing, model.SLOMissingBackend{ServiceKey: k, Reason: model.SLOBackendZeroTraffic})
		default:
			c.Missing = append(c.Missing, model.SLOMissingBackend{ServiceKey: k, Reason: model.SLOBackendNoSamples})
			c.Basis = model.SLOBasisObservedBackends
		}
	}
	for k, n := range requests {
		if n > 0 && !attributed[k] {
			c.Unattributed++
		}
	}
	return c
}

// withTargetCoverage 目标窗口与各档燃烧率的读数纳入了哪几个后端（assess 用；查看窗口的由 withViewCoverage 填）
func (a *assessment) withTargetCoverage(domains []model.DomainSLOResponseV2) {
	for i := range domains {
		d := &domains[i]
		otel, attributed := a.snapshotOf(d), a.attributed
		d.BurnCoverage = []model.SLOBackendCoverage{}
		if otel == nil || otel.SLOWindows == nil {
			continue
		}
		if d.Target != nil {
			if w, ok := slomodel.TargetWindow(d.Target.WindowDays); ok {
				d.TargetCoverage = coverageFor(d, w, otel.SLOWindows[w], attributed)
			}
		}
		for _, w := range slo.BurnRateWindows {
			if c := coverageFor(d, w, otel.SLOWindows[w], attributed); c != nil {
				d.BurnCoverage = append(d.BurnCoverage, *c)
			}
		}
	}
}

// withViewCoverage 查看窗口的读数纳入了哪几个后端；这一档没有请求、读数退回最近 5 分钟时（见 viewIngress）不给
func withViewCoverage(d *model.DomainSLOResponseV2, otel *cluster.OTelSnapshot, timeRange string, attributed map[string]bool) {
	if otel == nil || otel.SLOWindows == nil {
		return
	}
	win := otel.SLOWindows[timeRange]
	if win == nil || len(win.Current) == 0 {
		return
	}
	d.Coverage = coverageFor(d, timeRange, win, attributed)
}
