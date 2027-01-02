package infra

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// fillNodeRows 给节点视图补上基础设施节点表要的：角色、Pod 数（没结束的；已结束的另计）、状态标签。
// 状态沿用读数等级（与硬件矩阵同一套判定），⛔ 不另设阈值。
func fillNodeRows(views []model.NodeMetricsView, snap *cluster.ClusterSnapshot) {
	roles := map[string]string{}
	pods, finished := map[string]int{}, map[string]int{}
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
	}
	for i := range views {
		v := &views[i]
		v.Role = roles[v.NodeName]
		v.Pods = pods[v.NodeName]
		v.FinishedPods = finished[v.NodeName]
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

// nodeStatus 内存吃紧优先于磁盘，再是连接跟踪表、对时；颜色取对应读数的等级。磁盘看每一块（与详情里那一格同一个判断），系统盘另看 inode 与忙不忙
func nodeStatus(v *model.NodeMetricsView) model.ViewStatus {
	if worse(v.Levels.Memory) {
		return model.ViewStatus{Tone: model.Tone(v.Levels.Memory), Code: model.NodeStatusMemoryTight}
	}
	if lv := diskLevel(v); worse(lv) {
		return model.ViewStatus{Tone: model.Tone(lv), Code: model.NodeStatusDisk}
	}
	if d := primaryVolume(v); v.Levels.Memory == model.HardwareUnknown && (d == nil || d.Level == model.HardwareUnknown) {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}
	}
	if s := v.SystemTroubles(); len(s) > 0 {
		return s[0]
	}
	return model.ViewStatus{Tone: model.ToneOK, Code: model.NodeStatusOK}
}

// diskLevel 各块盘里最要紧的等级
func diskLevel(v *model.NodeMetricsView) model.HardwareStatus {
	out := model.HardwareGood
	note := func(lv model.HardwareStatus) {
		if worse(lv) && out != model.HardwareCrit {
			out = lv
		}
	}
	for i := range v.Volumes {
		d := &v.Volumes[i]
		note(d.Level)
		if d.Primary && d.Volume.Row < len(v.Levels.Disks) {
			note(v.Levels.Disks[d.Volume.Row].Inode)
			note(v.Levels.Disks[d.Volume.Row].IOUtil)
		}
	}
	return out
}

func worse(s model.HardwareStatus) bool {
	return s == model.HardwareWarn || s == model.HardwareCrit
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
