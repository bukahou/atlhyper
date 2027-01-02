package insight

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// PlatformSource 集群底层正不正常（platformhealth.Service 满足；与页面「集群底层」那一块同一份）
type PlatformSource interface {
	PlatformHealth(ctx context.Context, clusterID string) model.PlatformHealth
}

// buildInfra 基础设施页：节点在不在线、谁吃紧（吃紧的原因来自哪个 Pod）、集群底层与硬件要注意的
func buildInfra(ctx context.Context, src InfraSource, platform PlatformSource, req Request) (*model.Insight, error) {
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
		in.topRestart = mostRestartedRecently(pods, time.Now().Add(-RecentTerminationWindow))
	}
	if platform != nil {
		health := platform.PlatformHealth(ctx, req.ClusterID)
		in.platform = &health
	}
	return infraInsight(in), nil
}

type infraInput struct {
	summary    *model.InfraSummary
	views      []model.NodeMetricsView
	health     *model.HardwareHealthResponse
	platform   *model.PlatformHealth // 集群底层；没有接上为 nil
	topRestart *podRestart           // 吃紧的节点上近期重启过的 Pod 里累计最多的；没有为 nil
}

// infraInput → 结论。优先级：有节点离线 > 有节点吃紧（内存先于磁盘，crit 先于 warn）> 一台都没有读数 > 底层或硬件有要留意的 > 都正常
func infraInsight(in infraInput) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK}
	usage := in.summary.NodeUsage
	total := 0
	if usage.TotalNodes != nil {
		total = *usage.TotalNodes
	}
	tight := tightNode(in.views)
	platformPhrase, platformTone := platformAttention(in.platform)
	systemPhrase, systemTone := systemAttention(in.views)
	attention := slices.Concat(platformPhrase, systemPhrase, hardwarePhrases(in.health))

	noReadings := phrases.CodeInfraNoReadings
	switch {
	case in.summary.NodeMetricsOverdue:
		noReadings = phrases.CodeInfraAgentsUnheard
	case in.summary.CPUPending:
		noReadings = phrases.CodeInfraCPUPending
	}

	switch {
	case usage.OnlineNodes != nil && *usage.OnlineNodes < total:
		out.Tone = model.ToneCrit
		out.Headline = model.NewPhrase(phrases.CodeInfraOffline, map[string]any{"offline": total - *usage.OnlineNodes, "total": total})
	case tight != nil && tight.Status.Code == model.NodeStatusMemoryTight:
		out.Tone = tight.Status.Tone
		out.Headline = model.NewPhrase(phrases.CodeInfraMemoryTight, map[string]any{"total": total, "node": tight.NodeName})
	case tight != nil:
		out.Tone = tight.Status.Tone
		out.Headline = model.NewPhrase(phrases.CodeInfraDisk, map[string]any{"total": total, "node": tight.NodeName})
	case !usage.HasReadings(): // 用到多少不知道：⛔ 不拿 0 判成够用
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(noReadings, nil)
	case len(attention) > 0:
		out.Headline = model.NewPhrase(phrases.CodeInfraAttention, map[string]any{"total": total})
	default:
		out.Headline = model.NewPhrase(phrases.CodeInfraOK, map[string]any{"total": total})
	}

	if tight != nil {
		if tight.Status.Code == model.NodeStatusMemoryTight {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeInfraNodeMemory, map[string]any{"pct": round1(tight.Memory.UsagePct)}))
		} else {
			for _, one := range diskPhrases(tight) {
				if one.Code == phrases.CodeNodeDisk {
					one.Code = phrases.CodeInfraNodeDisk
				}
				out.Detail = append(out.Detail, one)
			}
		}
		if in.topRestart != nil {
			out.Detail = append(out.Detail, in.topRestart.phrase(phrases.CodeInfraPodRestartedAt, phrases.CodeInfraPodRestarting))
		}
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewNode, Target: model.InsightTarget{Kind: "node", Ref: tight.NodeName}})
	}
	out.Detail = append(out.Detail, attention...)
	switch {
	case tight != nil:
	case usage.HasReadings():
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeInfraUsage, map[string]any{"cpuPct": round1(*usage.AvgCPUPct), "memoryPct": round1(*usage.AvgMemPct)}))
	case out.Headline.Code != noReadings:
		out.Detail = append(out.Detail, model.NewPhrase(noReadings, nil))
	}
	switch {
	case platformTone == model.ToneCrit || systemTone == model.ToneCrit:
		out.Tone = model.ToneCrit
	case len(attention) > 0 && (out.Tone == model.ToneOK || out.Tone == model.ToneUnknown):
		out.Tone = model.ToneWarn
	}
	if n := unknownNodes(in.views); n > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeInfraNodesNoData, map[string]any{"count": n}))
	}
	out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewCapacity, Target: model.InsightTarget{Kind: "capacity"}})
	return out
}

// tightNode 最吃紧的节点：crit 先于 warn，内存先于磁盘，同级取第一个（节点按名字有序）
func tightNode(views []model.NodeMetricsView) *model.NodeMetricsView {
	var best *model.NodeMetricsView
	score := func(v *model.NodeMetricsView) int {
		s := 0
		if v.Status.Code != model.NodeStatusMemoryTight && v.Status.Code != model.NodeStatusDisk {
			return 0 // 别的不是吃紧，另外说
		}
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

// platformRowDrops 丢包不是四行之一，在 platformRow 参数里这样写
const platformRowDrops = "drops"

// platformAttention 集群底层有几项写着「留意」或「出事」、最重的是哪一项（丢包比平时多也算）；都没有时为空
func platformAttention(p *model.PlatformHealth) ([]model.Phrase, model.Tone) {
	if p == nil {
		return nil, model.ToneOK
	}
	count, first, tone := 0, "", model.ToneOK
	see := func(row string, t model.Tone) {
		if t != model.ToneWarn && t != model.ToneCrit {
			return
		}
		count++
		if first == "" || t == model.ToneCrit && tone != model.ToneCrit {
			first, tone = row, t
		}
	}
	for _, row := range p.Rows {
		see(row.Key, row.Tone)
	}
	if p.Drops != nil {
		see(platformRowDrops, p.Drops.Tone)
	}
	if count == 0 {
		return nil, model.ToneOK
	}
	return []model.Phrase{model.NewPhrase(phrases.CodeInfraPlatform, map[string]any{"count": count, "platformRow": first})}, tone
}

// hardwarePhrases 硬件要注意的第一处（温度写多少度、比别的节点高多少），与另外还有几个节点
func hardwarePhrases(health *model.HardwareHealthResponse) []model.Phrase {
	node, more := hardwareAttention(health)
	if node == "" {
		return nil
	}
	out := issuePhrases(&health.Issues[0])
	if more > 0 {
		out = append(out, model.NewPhrase(phrases.CodeInfraHardwareMore, map[string]any{"count": more}))
	}
	return out
}

// issuePhrases 一处要注意的硬件：温度写是哪个探头、十分钟平均多少度、比别的节点上同一种探头高多少，另写 CPU 自带的那个
func issuePhrases(is *model.HardwareIssue) []model.Phrase {
	if is.Unit != "celsius" || is.Value == nil {
		return []model.Phrase{model.NewPhrase(phrases.CodeInfraHardware, map[string]any{"node": is.NodeName, "part": is.Part})}
	}
	params, code := map[string]any{"node": is.NodeName, "part": is.Part, "probe": is.Probe, "device": is.Device, "celsius": *is.Value}, phrases.CodeInfraHardwareTemp
	if is.AboveOthers != nil {
		params["above"], code = *is.AboveOthers, phrases.CodeInfraHardwareTempAbove
	}
	out := []model.Phrase{model.NewPhrase(code, params)}
	if is.CPUTempC != nil {
		out = append(out, model.NewPhrase(phrases.CodeInfraCPUProbe, map[string]any{"celsius": *is.CPUTempC}))
	}
	return out
}

// hardwareAttention 要注意的硬件里排第一的那一处，以及另外还有几个节点要注意（顺序由硬件判定给出）
func hardwareAttention(health *model.HardwareHealthResponse) (node string, more int) {
	if health == nil || len(health.Issues) == 0 {
		return "", 0
	}
	first := health.Issues[0]
	others := map[string]bool{}
	for _, is := range health.Issues {
		if is.NodeName != first.NodeName {
			others[is.NodeName] = true
		}
	}
	return first.NodeName, len(others)
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
