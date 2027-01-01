// disk_troubles.go 自带检测「盘快满了」：节点的数据盘，与外面的机器的各块盘。要不要注意与页面同一个判断（model.NodeVolumesOf）。

package capacity

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 已经说过的要好得多了才算好：剩多少、几天满就在线上来回时不反复说
const (
	settledDays      = 45
	settledLeftPct   = 7.0
	settledSystemPct = 85.0
)

// diskReadingOld 这么久没有新读数的不判：查监控数据的那一头断了时，送来的一直是同一份旧的
const diskReadingOld = 5 * time.Minute

// hostKey 一个集群里的一台节点或机器；两边的名字不会重
type hostKey struct{ clusterID, name string }

// diskRound 一轮里各台机器的盘（aiops.MachineTroubles）
type diskRound struct {
	all []aiops.MachineTrouble
	// volumes 这一轮看得到自己的盘的各台；known 是还在的、没有新读数的也算
	volumes map[hostKey][]model.NodeVolume
	known   map[hostKey]bool
	seen    map[string]bool // 有快照、在线的集群
}

// DiskTroubles 见 alertcond.DiskSource
func (s *Service) DiskTroubles(told func(clusterID, target string) bool) aiops.MachineTroubles {
	round := &diskRound{volumes: map[hostKey][]model.NodeVolume{}, known: map[hostKey]bool{}, seen: map[string]bool{}}
	agents, err := s.clusters.ListAgents()
	if err != nil {
		log.Warn("读集群列表失败，这一轮不判各块盘", "err", err)
		return round
	}
	for _, a := range agents {
		if a.ClusterID == "" || a.Status == agentmodel.StatusOffline || round.seen[a.ClusterID] {
			continue
		}
		snap, err := s.snaps.GetSnapshot(a.ClusterID)
		if err != nil || snap == nil {
			continue
		}
		round.seen[a.ClusterID] = true
		for i := range snap.Nodes {
			round.known[hostKey{a.ClusterID, snap.Nodes[i].GetName()}] = true
		}
		s.judgeHosts(round, a.ClusterID, snap, told)
	}
	return round
}

func (s *Service) judgeHosts(round *diskRound, clusterID string, snap *cluster.ClusterSnapshot, told func(clusterID, target string) bool) {
	if snap.OTel == nil {
		return
	}
	judge := func(nm *metrics.NodeMetrics, outside bool) {
		kind := aiops.EntityNodeDisk
		if outside {
			kind = aiops.EntityMachineDisk
		}
		host := hostKey{clusterID, nm.NodeName}
		if outside && s.machines != nil && !s.machines.IsRegistered(clusterID, nm.NodeName) {
			return
		}
		round.known[host] = true
		if slices.Contains(nm.Unavailable, metrics.SectionDisks) || len(nm.Disks) == 0 || !nm.Timestamp.IsZero() && s.now().Sub(nm.Timestamp) > diskReadingOld {
			return
		}
		list := model.NodeVolumesOf(nm, func(v *metrics.DiskVolume) model.DiskOutlook { return s.DiskOutlook(clusterID, nm.NodeName, v) })
		round.volumes[host] = list
		for i := range list {
			v := &list[i]
			if v.Role == model.DiskRoleBoot || v.Primary && !outside { // 节点的系统盘由「和平时比」看
				continue
			}
			target, already := targetOf(clusterID, nm.NodeName, v, told)
			if sev := severityOf(v, already); sev != "" {
				round.all = append(round.all, aiops.MachineTrouble{Detector: aiops.DetectorDiskFilling, ClusterID: clusterID, Target: target, Kind: kind,
					Value: int(v.UsagePct), Severity: sev, Disk: &aiops.DiskTrouble{Host: nm.NodeName, Outside: outside, Mount: v.Mount, Role: string(v.Role),
						TotalBytes: v.TotalBytes, LeftBytes: v.AvailBytes, LeftPct: v.LeftPct, Days: v.Outlook.Days}})
			}
		}
	}
	for i := range snap.OTel.MetricsNodes {
		judge(&snap.OTel.MetricsNodes[i], false)
	}
	for i := range snap.OTel.Machines {
		judge(&snap.OTel.Machines[i], true)
	}
}

// targetOf 这块盘叫什么：说过的、还没有好的那一件用的是它的哪个挂载点，就接着用哪个
func targetOf(clusterID, host string, v *model.NodeVolume, told func(clusterID, target string) bool) (target string, already bool) {
	for _, mount := range v.Volume.Mounts {
		if t := aiops.DiskTarget(host, mount); told(clusterID, t) {
			return t, true
		}
	}
	return aiops.DiskTarget(host, v.Mount), false
}

// severityOf 多重；没有事为空。系统盘到要紧才说（与节点的硬线同一条）
func severityOf(v *model.NodeVolume, already bool) string {
	switch {
	case v.Level == model.HardwareCrit:
		return severity.High
	case v.Level == model.HardwareWarn && v.Role == model.DiskRoleData, already && !settled(v):
		return severity.Medium
	}
	return ""
}

func settled(v *model.NodeVolume) bool {
	if v.Role != model.DiskRoleData {
		return v.UsagePct < settledSystemPct
	}
	return v.LeftPct >= settledLeftPct && (v.Outlook.Days == nil || *v.Outlook.Days > settledDays)
}

func (r *diskRound) All() []aiops.MachineTrouble { return r.all }

// Over 盘拔走了、机器没有了不算好了，也不接着说；没有新读数时说不出
func (r *diskRound) Over(_, clusterID, target string) (over string, known bool) {
	if !r.seen[clusterID] {
		return "", false
	}
	name, mount := aiops.SplitDiskTarget(target)
	host := hostKey{clusterID, name}
	list, read := r.volumes[host]
	switch {
	case !r.known[host]:
		return aiops.ItemOverGone, true
	case !read:
		return "", false
	}
	for i := range list {
		if list[i].Volume.Has(mount) {
			return "", true
		}
	}
	return aiops.ItemOverGone, true
}

var _ alertcond.DiskSource = (*Service)(nil)
