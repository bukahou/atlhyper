package query

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

const (
	// usageLook 看开始前后各多久
	usageLook = 5 * time.Minute
	// usageFillLook 盘快满的看开始之前多久
	usageFillLook = time.Hour
	// usageLinkLook 点过去的那一段，前后各多给一些，看得出平时是什么样
	usageLinkLook = 15 * time.Minute

	maxUsageItems    = 4 // 一起事件最多说几样
	maxUsagePrograms = 3 // 一样最多点几个名
	usageTimeout     = 10 * time.Second
)

// ProgramUsageReader 一台节点或机器一段时间里谁在用（chainsource.AgentEvidenceReader 满足）
type ProgramUsageReader interface {
	ProgramUsage(ctx context.Context, clusterID, host string, from, to time.Time) (metrics.ProgramUsage, error)
}

// usageOfMetric 节点上的哪几项异常与谁在用有关，看的是哪一样
var usageOfMetric = map[string]struct {
	resource metrics.ProgramResource
	span     model.UsageSpan
}{
	"cpu_usage":           {metrics.ProgramCPU, model.UsageAtPeak},
	"psi_cpu":             {metrics.ProgramCPU, model.UsageAtPeak},
	"node.cpu":            {metrics.ProgramCPU, model.UsageAtPeak},
	"node.temperature":    {metrics.ProgramCPU, model.UsageAtPeak},
	"memory_usage":        {metrics.ProgramMemory, model.UsageAtPeak},
	"psi_memory":          {metrics.ProgramMemory, model.UsageAtPeak},
	"memory_pressure":     {metrics.ProgramMemory, model.UsageAtPeak},
	"node.memory":         {metrics.ProgramMemory, model.UsageAtPeak},
	"psi_io":              {metrics.ProgramDisk, model.UsageAtPeak},
	aiops.MetricDiskWrite: {metrics.ProgramWrite, model.UsageAtPeak},
	"disk_usage":          {metrics.ProgramWrite, model.UsageBefore},
	"disk_pressure":       {metrics.ProgramWrite, model.UsageBefore},
	"node.disk":           {metrics.ProgramWrite, model.UsageBefore},
}

type usageAsk struct {
	item     model.IncidentUsage
	from, to time.Time
}

// GetIncidentPrograms 一起事件开始那会儿谁在用（这一轮的）。取不到的那一样写明为什么，不算这次请求失败
func (q *AIOpsQuery) GetIncidentPrograms(ctx context.Context, incidentID string, now time.Time) (*model.IncidentPrograms, error) {
	if q.aiopsEngine == nil {
		return nil, model.ErrIncidentNotFound
	}
	detail, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, model.ErrIncidentNotFound
	}
	signals, err := q.aiopsEngine.GetIncidentSignals(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	detail, signals = chain.CurrentRound(detail, signals)
	asks := usageAsks(detail, signals, now)
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i := range asks {
		wg.Go(func() { q.nameUsage(ctx, detail.ClusterID, &asks[i]) })
	}
	wg.Wait()
	out := &model.IncidentPrograms{Items: []model.IncidentUsage{}}
	for _, ask := range asks {
		if ask.item.State != model.ProgramsOff { // 自己关掉的，不用在事件里再说
			out.Items = append(out.Items, ask.item)
		}
	}
	return out, nil
}

func (q *AIOpsQuery) nameUsage(ctx context.Context, clusterID string, ask *usageAsk) {
	host := ask.item.Host
	if ask.item.Outside {
		host = machine.HostID(host)
		if snap := q.snapshotOf(clusterID); snap != nil && snap.OTel != nil && slices.ContainsFunc(snap.OTel.Machines, func(m metrics.NodeMetrics) bool { return m.NodeName == ask.item.Host && !m.OnLinux() }) {
			ask.item.State = model.ProgramsNotOnMac
			return
		}
	}
	if q.evidence.Programs == nil {
		return
	}
	usage, err := q.evidence.Programs.ProgramUsage(ctx, clusterID, host, ask.from, ask.to)
	if refused := (interface{ ResultCode() string })(nil); errors.As(err, &refused) && refused.ResultCode() == command.CodeInvalidParams {
		ask.item.State = model.ProgramsStationOld // 参数在这边写死的：是它还不认得这种查询
		return
	}
	if err != nil {
		chainLog.Warn("查事件开始那会儿谁在用失败，这一样写没有答上来", "host", host, "err", err)
		return
	}
	view := model.MachineProgramsOf(&usage, model.ProgramsStateOf(usage), ask.from, ask.to)
	ask.item.NameFrom(&view, maxUsagePrograms)
}

// usageAsks 要问哪几台的哪几样：每台每样一次，从最早出问题的说起
func usageAsks(detail *aiops.IncidentDetail, signals []aiops.MemberSignal, now time.Time) []usageAsk {
	var asks []usageAsk
	add := func(host string, outside bool, resource metrics.ProgramResource, span model.UsageSpan, onset time.Time) {
		if host == "" || onset.IsZero() || len(asks) == maxUsageItems ||
			slices.ContainsFunc(asks, func(a usageAsk) bool {
				return a.item.Host == host && a.item.Outside == outside && a.item.Resource == resource
			}) {
			return
		}
		ask := usageAsk{from: onset.Add(-usageLook), to: earlier(onset.Add(usageLook), now)}
		if span == model.UsageBefore {
			ask.from, ask.to = onset.Add(-usageFillLook), onset
		}
		ask.item = model.NewIncidentUsage(host, outside, resource, span, earlier(ask.from, onset.Add(-usageLinkLook)), earlier(onset.Add(usageLinkLook), now))
		asks = append(asks, ask)
	}
	if detail.Detector != nil && detail.Detector.Key == aiops.DetectorDiskFilling {
		_, kind, target := aiops.SplitEntityKey(detail.Subject)
		host, _ := aiops.SplitDiskTarget(target)
		add(host, kind == aiops.EntityMachineDisk, metrics.ProgramWrite, model.UsageBefore, detail.StartedAt)
	}
	signals = slices.Clone(signals)
	slices.SortStableFunc(signals, func(a, b aiops.MemberSignal) int { return a.FirstSeen.Compare(b.FirstSeen) })
	for _, s := range signals {
		_, kind, name := aiops.SplitEntityKey(s.EntityKey)
		if about, ok := usageOfMetric[s.Metric]; ok && kind == "node" {
			add(name, false, about.resource, about.span, s.FirstSeen)
		}
	}
	return asks
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
