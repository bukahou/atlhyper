package sloview

import (
	"context"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/probe"
)

// ProbeSource 从集群外面打开各个网址的结果（probes.Service 满足）
type ProbeSource interface {
	List(ctx context.Context, clusterID string) (*model.ProbeList, error)
}

// probeWait 最多等探测结果这么久：它要向 Station 现查，等不到时入口照列，只是没有探测那一段（查询照跑，下一次刷新就有）
const probeWait = 5 * time.Second

// Page SLO 页：入口列表（见 Domains）加上从外面打开的结果，合成一张表；只有探测、没有请求的网址也各占一行
// pageRef 给服务页认的名字（namespace/name，见 service.QueryServices.ServicePageRef）
func Page(ctx context.Context, src Source, probes ProbeSource, clusterID, timeRange string, envs Environments, pageRef func(ref string) string) (*model.SLODomainsResponseV2, error) {
	a, err := assess(ctx, src, clusterID)
	if err != nil {
		return nil, err
	}
	state := a.addProbes(ctx, probes, clusterID)
	resp := a.response(timeRange, envs)
	resp.Probes = state
	for _, d := range resp.Domains {
		for i := range d.Services {
			s := &d.Services[i]
			if s.Namespace != "" {
				s.PageNamespace, s.PageService, _ = strings.Cut(pageRef(s.Namespace+"/"+s.ServiceName), "/")
			}
		}
	}
	return resp, nil
}

// addProbes 把探测结果放到各自的入口上；入口列表里没有的网址加一行（没有请求，汇总里算作没有请求的）
func (a *assessment) addProbes(ctx context.Context, probes ProbeSource, clusterID string) model.SLOProbes {
	if probes == nil {
		return model.SLOProbes{}
	}
	ctx, cancel := context.WithTimeout(ctx, probeWait)
	defer cancel()
	list, err := probes.List(ctx, clusterID)
	if err != nil {
		sloLog.Warn("读探测结果失败，入口照列", "cluster", clusterID, "err", err)
		return model.SLOProbes{Unread: agentquery.FailureOf(err)}
	}
	at := make(map[string]int, len(a.domains))
	for i, d := range a.domains {
		at[d.Domain] = i
	}
	extra := []model.DomainSLOResponseV2{}
	for i := range list.Items {
		it := &list.Items[i]
		if j, ok := at[it.Host]; ok {
			a.domains[j].Probe = it
			continue
		}
		d := assessDomain(it.Host, it.Last == nil || it.Last.Scheme != probe.SchemeHTTP, []model.ServiceSLO{}, resolveTarget(a.targets, it.Host), a.otel, a.windows)
		describe(&d)
		d.Probe, d.EnvGroup = it, it.EnvGroup
		extra = append(extra, d)
	}
	if len(extra) > 0 {
		withTargetCoverage(extra, a.otel, a.attributed)
		a.domains = append(a.domains, extra...)
		services := a.summary.TotalServices
		a.summary = summarize(a.domains, nil)
		a.summary.TotalServices = services
	}
	for i := range a.domains {
		a.domains[i].ProbeInList = probeInList(&a.domains[i])
	}
	return model.SLOProbes{Reason: list.Reason}
}

// probeInList 列表里这一行要不要写出探测的结果。没填检查地址时探测判断不了好坏，但有请求的网址按请求就说得出：
// 那时在名字旁边写「判断不了」会和它的读数打架，只在点开的详情里说
func probeInList(d *model.DomainSLOResponseV2) bool {
	if d.Probe == nil {
		return false
	}
	switch d.Probe.Tag {
	case model.ProbeTagUnreachable, model.ProbeTagFailing, model.ProbeTagCertExpiring, model.ProbeTagInsideBlocked:
		return true
	case model.ProbeTagUnverified:
		return d.Status == statusUnknown
	}
	return false
}
