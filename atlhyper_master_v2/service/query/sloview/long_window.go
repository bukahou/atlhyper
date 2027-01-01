package sloview

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// 30 天、90 天：快照里没有（ClickHouse 只留 7 天），由主控存着的各小时合出来，放进这一次用的快照的浅拷贝，后面照旧走同一套算法。
// 每个入口各看各的：域名换过后端时，换之前的算当时的后端（见 slo.EntryHistory）。都是 7 天以内的不去读，快照原样用

// longWindows nil = 这一次用不到
type longWindows struct {
	history *slo.EntryHistory
	idle    []string // 快照的几档里有样本的后端：在长窗口里没出现的，是没有请求，不是没采到
}

// longWindows 查看窗口是长的，或有入口按长的判时才读
func (v view) longWindows(ctx context.Context, clusterID string, otel *cluster.OTelSnapshot, timeRange string, targets map[string]model.SLOTargetResponse) (*longWindows, error) {
	need := slomodel.IsLongWindow(timeRange)
	for _, t := range targets {
		w, _ := slomodel.TargetWindow(t.WindowDays)
		need = need || slomodel.IsLongWindow(w)
	}
	if !need {
		return nil, nil
	}
	h, err := v.src.GetSLOEntryHistory(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读存着的入口统计: %w", err)
	}
	return &longWindows{history: h, idle: sampledBackends(otel)}, nil
}

func sampledBackends(otel *cluster.OTelSnapshot) (keys []string) {
	if otel == nil {
		return nil
	}
	for _, w := range otel.SLOWindows {
		if w == nil {
			continue
		}
		for _, ing := range w.Current {
			keys = append(keys, ing.ServiceKey)
		}
		if w.Coverage != nil {
			keys = append(keys, w.Coverage.IdleBackends...)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// snapshot 这个入口看到的快照：原来的几档照旧，另有它自己的 30 天、90 天
func (l *longWindows) snapshot(otel *cluster.OTelSnapshot, entry slo.Entry) *cluster.OTelSnapshot {
	if l == nil {
		return otel
	}
	own := &cluster.OTelSnapshot{}
	if otel != nil {
		*own = *otel
	}
	if own.SLOWindows = maps.Clone(own.SLOWindows); own.SLOWindows == nil {
		own.SLOWindows = map[string]*slomodel.SLOWindowData{}
	}
	for _, w := range slomodel.LongWindows {
		data := l.history.Window(w, entry)
		if held, _ := l.history.HeldIn(w); held > 0 {
			data.Coverage.IdleBackends = slices.DeleteFunc(slices.Clone(l.idle), func(key string) bool {
				return slices.ContainsFunc(data.Current, func(ing slomodel.IngressSLO) bool { return ing.ServiceKey == key })
			})
		}
		own.SLOWindows[w] = data
	}
	return own
}

// withHeld 看的是长窗口、存着的不满这么久时，写明实际有多久、从哪一刻起；满了、7 天以内的都是 null
func (l *longWindows) withHeld(resp *model.SLODomainsResponseV2, timeRange string) {
	if l == nil || !slomodel.IsLongWindow(timeRange) {
		return
	}
	held, from := l.history.HeldIn(timeRange)
	if held >= slomodel.WindowDuration(timeRange)-slo.FullSpanSlack {
		return
	}
	seconds := int64(held.Seconds())
	resp.HeldSeconds, resp.DataFrom = &seconds, from
}

// entryOf 这一行是哪个入口
func (a *assessment) entryOf(host string, services []model.ServiceSLO) slo.Entry {
	e := slo.Entry{Host: host, Backends: domainKeys(&model.DomainSLOResponseV2{Services: services})}
	for _, key := range a.backends[host] {
		if !slices.Contains(e.Backends, key) {
			e.Elsewhere = append(e.Elsewhere, key)
		}
	}
	return e
}

// snapshotOf 这个入口看到的快照（见 longWindows.snapshot）
func (a *assessment) snapshotOf(d *model.DomainSLOResponseV2) *cluster.OTelSnapshot {
	return a.long.snapshot(a.otel, a.entryOf(d.Domain, d.Services))
}

// judge 一个入口按自己的目标窗口判（见 assessDomain）
func (a *assessment) judge(host string, tls bool, services []model.ServiceSLO) model.DomainSLOResponseV2 {
	own, windows := a.otel, a.windows
	if a.long != nil {
		own = a.long.snapshot(a.otel, a.entryOf(host, services))
		windows = newTargetWindows(own)
	}
	return assessDomain(host, tls, services, resolveTarget(a.targets, host), own, windows)
}
