package insight

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// buildNode 节点详情：吃紧的原因来自哪个 Pod、其余 Pod 是否正常、这个节点的硬件
func buildNode(ctx context.Context, src InfraSource, req Request) (*model.Insight, error) {
	views, err := src.ListNodeMetricsViews(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	var node *model.NodeMetricsView
	for i := range views {
		if views[i].NodeName == req.Key {
			node = &views[i]
		}
	}
	if node == nil {
		return nil, ErrNotFound
	}
	pods, err := src.GetPods(ctx, req.ClusterID, model.PodQueryOpts{NodeName: req.Key, SortBy: model.PodSortMemory})
	if err != nil {
		return nil, err
	}
	health, err := src.GetHardwareHealth(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	return nodeInsight(node, pods, health, time.Now()), nil
}

func nodeInsight(node *model.NodeMetricsView, pods []cluster.Pod, health *model.HardwareHealthResponse, now time.Time) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK}
	top := ""
	if len(pods) > 0 && pods[0].Status.MemoryUsage != "" {
		top = pods[0].Summary.Name // 已按内存用量从高到低
	}
	cutoff := now.Add(-RecentTerminationWindow)
	restarting := mostRestartedRecently(pods, cutoff)

	nic := nicPhrase(node.NIC)
	system, systemTone := systemPhrases(node)

	switch node.Status.Code {
	case model.NodeStatusMemoryTight:
		out.Tone = node.Status.Tone
		out.Headline = model.NewPhrase(phrases.CodeNodeMemoryTight, map[string]any{"pct": round1(node.Memory.UsagePct)})
		if top != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeNodePressureFrom, map[string]any{"pod": top}))
		}
		if i := node.NamedVolume; i != nil && *i < len(node.Volumes) { // 内存先说，快满了的盘也说
			out.Detail = append(out.Detail, volumePhrase(&node.Volumes[*i]))
		}
	case model.NodeStatusDisk:
		out.Tone = node.Status.Tone
		disk := diskPhrases(node)
		out.Headline, out.Detail = disk[0], append(out.Detail, disk[1:]...)
	case model.NodeStatusUnknown:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeNodeNoReading, nil)
	default:
		out.Headline = model.NewPhrase(phrases.CodeNodeOK, nil)
		if nic != nil { // 断过网卡时不说「一切正常」
			out.Headline, nic = *nic, nil
			out.Tone = model.ToneWarn
		} else if len(system) > 0 {
			out.Headline, system = system[0], system[1:]
		}
		out.Detail = append(out.Detail, nodeUsagePhrase(node))
	}

	if nic != nil {
		out.Detail = append(out.Detail, *nic)
	}
	out.Detail = append(out.Detail, system...)
	if systemTone == model.ToneCrit || systemTone == model.ToneWarn && out.Tone != model.ToneCrit {
		out.Tone = systemTone
	}
	if killed := phrases.NodeOOMKilled(node, now); killed != nil { // 已经过去的事，不改结论
		out.Detail = append(out.Detail, *killed)
	}
	if restarting != nil {
		out.Detail = append(out.Detail, restarting.phrase(phrases.CodeNodePodRestartedAt, phrases.CodeNodePodRestarting))
		// 其余的分两种说（只数没结束的 Pod，与节点表的 Pod 数同一口径）：近期也重启过几个、近期没重启过几个
		restarted, calm := 0, 0
		for i := range pods {
			p := &pods[i]
			if p.Summary.Name == restarting.name || p.IsFinished() {
				continue
			}
			if _, recent := recentRestartOf(p, cutoff); recent {
				restarted++
			} else {
				calm++
			}
		}
		span := int(RecentTerminationWindow / time.Second)
		if restarted > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeNodeOthersRestarted, map[string]any{"count": restarted, "span": span}))
		}
		if calm > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeNodeOthersOK, map[string]any{"count": calm, "span": span}))
		}
	}

	var issue *model.HardwareIssue
	if health != nil {
		for i := range health.Issues {
			if health.Issues[i].NodeName == node.NodeName {
				issue = &health.Issues[i]
				break
			}
		}
	}
	if issue != nil {
		if issue.Unit == "celsius" {
			out.Detail = append(out.Detail, issuePhrases(issue)...)
		} else {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeNodeHardware, map[string]any{"part": issue.Part}))
		}
		if out.Tone == model.ToneOK {
			out.Tone = model.ToneWarn
		}
	} else if !slices.Contains(node.Unavailable, metrics.SectionHardware) { // 没查过不说通过
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeNodeHardwareOK, nil))
	}
	return out
}

// diskPhrases 哪块盘要注意、怎样了：系统盘有事时先说它，再说别的盘里最要紧的那块
func diskPhrases(node *model.NodeMetricsView) []model.Phrase {
	var out []model.Phrase
	if i := node.PrimaryDiskIndex; i != nil && *i < len(node.Levels.Disks) && *i < len(node.Disks) {
		lv := node.Levels.Disks[*i]
		if node.NamedVolume == nil || slices.ContainsFunc([]model.HardwareStatus{lv.Usage, lv.Inode, lv.IOUtil}, tight) {
			out = append(out, model.NewPhrase(phrases.CodeNodeDisk, map[string]any{"pct": round1(node.Disks[*i].UsagePct)}))
		}
	}
	if i := node.NamedVolume; i != nil && *i < len(node.Volumes) {
		out = append(out, volumePhrase(&node.Volumes[*i]))
	}
	if len(out) == 0 {
		out = append(out, model.NewPhrase(phrases.CodeNodeDisk, map[string]any{"pct": 0.0}))
	}
	return out
}

func tight(lv model.HardwareStatus) bool { return lv == model.HardwareWarn || lv == model.HardwareCrit }

func volumePhrase(v *model.NodeVolume) model.Phrase {
	switch {
	case v.Role != model.DiskRoleData:
		return model.NewPhrase(phrases.CodeNodeOtherDisk, map[string]any{"mount": v.Mount, "pct": round1(v.UsagePct)})
	case v.Outlook.Days != nil && *v.Outlook.Days <= model.DataDiskWarnDays:
		return model.NewPhrase(phrases.CodeNodeDataDiskDays, map[string]any{"mount": v.Mount, "leftBytes": v.AvailBytes, "days": round1(*v.Outlook.Days)})
	}
	return model.NewPhrase(phrases.CodeNodeDataDiskLeft, map[string]any{"mount": v.Mount, "leftBytes": v.AvailBytes, "leftPct": round1(v.LeftPct)})
}

// nicPhrase 网卡断着、最近断过时的一句（点名最近断的那块）；没断过、不知道时为 nil
func nicPhrase(v model.NodeNICView) *model.Phrase {
	var last *model.NICView
	for i := range v.NICs {
		n := &v.NICs[i]
		if n.State == v.State && n.LastDropAt != nil && (last == nil || n.LastDropAt.After(*last.LastDropAt)) {
			last = n
		}
	}
	if last == nil {
		return nil
	}
	params := map[string]any{"nic": last.Name, "lastAt": last.LastDropAt.UTC().Format(time.RFC3339)}
	code := phrases.CodeNodeNICDown
	if v.State == model.NICDropped {
		code, params["count"] = phrases.CodeNodeNICDropped, last.Drops
	}
	p := model.NewPhrase(code, params)
	return &p
}

// nodeUsagePhrase CPU、内存用了多少；CPU 还没有数、没采到时只说内存，⛔ 不写 0%
func nodeUsagePhrase(node *model.NodeMetricsView) model.Phrase {
	params := map[string]any{"memoryPct": round1(node.Memory.UsagePct)}
	switch {
	case node.HasRates(metrics.SectionCPU):
		params["cpuPct"] = round1(node.CPU.UsagePct)
		return model.NewPhrase(phrases.CodeNodeUsage, params)
	case slices.Contains(node.Pending, metrics.SectionCPU):
		return model.NewPhrase(phrases.CodeNodeUsageCPUPending, params)
	}
	return model.NewPhrase(phrases.CodeNodeMemoryUsage, params)
}
