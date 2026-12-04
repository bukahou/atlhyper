package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// fillNodeRows 给节点视图补上基础设施节点表要的：角色、Pod 数（没结束的；已结束的另计）、最近 1 小时的曲线、状态标签。
// 状态沿用读数等级（与硬件矩阵同一套判定），⛔ 不另设阈值。
func fillNodeRows(views []model.NodeMetricsView, snap *cluster.ClusterSnapshot) {
	roles := map[string]string{}
	pods, finished := map[string]int{}, map[string]int{}
	series := map[string]*model.NodeUsageSeries{}
	if snap != nil {
		for i := range snap.Nodes {
			n := &snap.Nodes[i]
			roles[n.Summary.Name] = nodeRole(n)
		}
		for i := range snap.Pods {
			p := &snap.Pods[i]
			node := p.GetNodeName()
			switch {
			case node == "":
			case p.IsFinished():
				finished[node]++
			default:
				pods[node]++
			}
		}
		if snap.OTel != nil {
			for _, s := range snap.OTel.NodeMetricsSeries {
				us := &model.NodeUsageSeries{CPU: make([]float64, 0, len(s.Points)), Memory: make([]float64, 0, len(s.Points))}
				for _, pt := range s.Points {
					us.CPU = append(us.CPU, round1(pt.CPUPct))
					us.Memory = append(us.Memory, round1(pt.MemPct))
				}
				series[s.NodeName] = us
			}
		}
	}
	for i := range views {
		v := &views[i]
		v.Role = roles[v.NodeName]
		v.Pods = pods[v.NodeName]
		v.FinishedPods = finished[v.NodeName]
		v.Series = series[v.NodeName]
		v.Status = nodeStatus(v)
	}
}

func nodeRole(n *cluster.Node) string {
	for _, r := range n.Summary.Roles {
		if r == "control-plane" || r == "master" {
			return "control-plane"
		}
	}
	return "worker"
}

// nodeStatus 内存吃紧优先于磁盘；颜色取对应读数的等级
func nodeStatus(v *model.NodeMetricsView) model.ViewStatus {
	if worse(v.Levels.Memory) {
		return model.ViewStatus{Tone: model.Tone(v.Levels.Memory), Code: model.NodeStatusMemoryTight}
	}
	if v.PrimaryDiskIndex != nil && *v.PrimaryDiskIndex < len(v.Levels.Disks) {
		d := v.Levels.Disks[*v.PrimaryDiskIndex]
		for _, lv := range []model.HardwareStatus{d.Usage, d.Inode, d.IOUtil} {
			if worse(lv) {
				return model.ViewStatus{Tone: model.Tone(lv), Code: model.NodeStatusDisk}
			}
		}
	}
	if v.Levels.Memory == model.HardwareUnknown && !primaryDiskKnown(v) {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}
	}
	return model.ViewStatus{Tone: model.ToneOK, Code: model.NodeStatusOK}
}

func primaryDiskKnown(v *model.NodeMetricsView) bool {
	if v.PrimaryDiskIndex == nil || *v.PrimaryDiskIndex >= len(v.Levels.Disks) {
		return false
	}
	return v.Levels.Disks[*v.PrimaryDiskIndex].Usage != model.HardwareUnknown
}

func worse(s model.HardwareStatus) bool {
	return s == model.HardwareWarn || s == model.HardwareCrit
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
