package insight

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// buildInfra 基础设施页：节点在不在线、谁吃紧（吃紧的原因来自哪个 Pod）、硬件要注意的
func buildInfra(ctx context.Context, src InfraSource, req Request) (*model.Insight, error) {
	summary, err := src.GetInfraSummary(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	views, err := src.ListNodeMetricsViews(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	health, err := src.GetHardwareHealth(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	in := infraInput{summary: summary, views: views, health: health}
	if node := tightNode(views); node != nil {
		pods, err := src.GetPods(ctx, req.ClusterID, model.PodQueryOpts{NodeName: node.NodeName})
		if err != nil {
			return nil, err
		}
		in.topPod, in.topRestarts = mostRestarted(pods)
	}
	return infraInsight(in), nil
}

type infraInput struct {
	summary     *model.InfraSummary
	views       []model.NodeMetricsView
	health      *model.HardwareHealthResponse
	topPod      string // 吃紧的节点上重启最多的 Pod（没有重启过的为空）
	topRestarts int32
}

// infraInput → 结论。优先级：有节点离线 > 有节点吃紧（内存先于磁盘，crit 先于 warn）> 都正常
func infraInsight(in infraInput) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK}
	total, online := in.summary.TotalNodes, in.summary.OnlineNodes
	tight := tightNode(in.views)

	switch {
	case online < total:
		out.Tone = model.ToneCrit
		out.Headline = model.NewPhrase(CodeInfraOffline, map[string]any{"offline": total - online, "total": total})
	case tight != nil && tight.Status.Code == model.NodeStatusMemoryTight:
		out.Tone = tight.Status.Tone
		out.Headline = model.NewPhrase(CodeInfraMemoryTight, map[string]any{"total": total, "node": tight.NodeName})
	case tight != nil:
		out.Tone = tight.Status.Tone
		out.Headline = model.NewPhrase(CodeInfraDisk, map[string]any{"total": total, "node": tight.NodeName})
	default:
		out.Headline = model.NewPhrase(CodeInfraOK, map[string]any{"total": total})
	}

	if tight != nil {
		if tight.Status.Code == model.NodeStatusMemoryTight {
			out.Detail = append(out.Detail, model.NewPhrase(CodeInfraNodeMemory, map[string]any{"pct": round1(tight.Memory.UsagePct)}))
		} else if i := tight.PrimaryDiskIndex; i != nil && *i < len(tight.Disks) {
			out.Detail = append(out.Detail, model.NewPhrase(CodeInfraNodeDisk, map[string]any{"pct": round1(tight.Disks[*i].UsagePct)}))
		}
		if in.topPod != "" {
			out.Detail = append(out.Detail, model.NewPhrase(CodeInfraPodRestarting, map[string]any{"pod": in.topPod, "restarts": in.topRestarts}))
		}
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewNode, Target: model.InsightTarget{Kind: "node", Ref: tight.NodeName}})
	} else {
		out.Detail = append(out.Detail, model.NewPhrase(CodeInfraUsage, map[string]any{"cpuPct": round1(in.summary.AvgCPUPct), "memoryPct": round1(in.summary.AvgMemPct)}))
	}

	if node, part, more := hardwareAttention(in.health); node != "" {
		out.Detail = append(out.Detail, model.NewPhrase(CodeInfraHardware, map[string]any{"node": node, "part": part}))
		if more > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(CodeInfraHardwareMore, map[string]any{"count": more}))
		}
		if out.Tone == model.ToneOK {
			out.Tone = model.ToneWarn
		}
	}
	if n := unknownNodes(in.views); n > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeInfraNodesNoData, map[string]any{"count": n}))
	}
	out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewCapacity, Target: model.InsightTarget{Kind: "capacity"}})
	return out
}

// tightNode 最吃紧的节点：crit 先于 warn，内存先于磁盘，同级取第一个（节点按名字有序）
func tightNode(views []model.NodeMetricsView) *model.NodeMetricsView {
	var best *model.NodeMetricsView
	score := func(v *model.NodeMetricsView) int {
		s := 0
		switch v.Status.Tone {
		case model.ToneCrit:
			s = 20
		case model.ToneWarn:
			s = 10
		default:
			return 0
		}
		if v.Status.Code == model.NodeStatusMemoryTight {
			s++
		}
		return s
	}
	for i := range views {
		if score(&views[i]) > 0 && (best == nil || score(&views[i]) > score(best)) {
			best = &views[i]
		}
	}
	return best
}

func unknownNodes(views []model.NodeMetricsView) int {
	n := 0
	for i := range views {
		if views[i].Status.Code == model.NodeStatusUnknown {
			n++
		}
	}
	return n
}

// hardwareAttention 硬件矩阵里第一个要注意的节点与部件，以及另外还有几个节点要注意
func hardwareAttention(health *model.HardwareHealthResponse) (node, part string, more int) {
	if health == nil {
		return "", "", 0
	}
	for i := range health.Rows {
		r := &health.Rows[i]
		p := worstPart(r)
		if p == "" {
			continue
		}
		if node == "" {
			node, part = r.NodeName, p
		} else {
			more++
		}
	}
	return node, part, more
}

func worstPart(r *model.HardwareRow) string {
	bad := func(s model.HardwareStatus) bool { return s == model.HardwareWarn || s == model.HardwareCrit }
	switch {
	case r.DiskAwait != nil && bad(r.DiskAwait.Status):
		return PartDiskAwait
	case r.CPUTemp != nil && bad(r.CPUTemp.Status):
		return PartCPUTemp
	case r.DiskTemp != nil && bad(r.DiskTemp.Status):
		return PartDiskTemp
	case r.OtherTemp != nil && bad(r.OtherTemp.Status):
		return PartOtherTemp
	case r.Undervolt != nil && bad(r.Undervolt.Status):
		return PartUndervolt
	case r.Fan != nil && bad(r.Fan.Status):
		return PartFan
	case r.CPUFreq != nil && bad(r.CPUFreq.Status):
		return PartCPUFreq
	}
	return ""
}

func mostRestarted(pods []cluster.Pod) (string, int32) {
	name, most := "", int32(0)
	for i := range pods {
		if r := pods[i].Status.Restarts; r > most {
			name, most = pods[i].Summary.Name, r
		}
	}
	return name, most
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
