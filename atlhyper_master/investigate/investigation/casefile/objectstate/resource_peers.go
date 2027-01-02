// 调查上下文：同命名空间、同容器名的其他 Pod 这段时间的状态（重启、被结束的原因、有没有开事件）
//
// 同一组副本常先后出同样的事（各自由不同的属主管、没有共同的直接属主时，依赖图与拓扑归并都连不上它们）；
// 后端按快照列出来，模型不用自己一个个查就能看到「别的副本也被结束了」
package objectstate

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

const (
	maxPeerPods = 10 // 最多列几个
	// maxPeerIncidents 认「有没有开事件」时最多看几起（最近出问题的在前）
	maxPeerIncidents = 200
	// peerIncidentLookback 认「有没有开事件」时看这一轮起点前多久开立的
	peerIncidentLookback = time.Hour
)

type peerEvidence struct {
	// round 这一轮：同类 Pod 创建晚于起点（被删掉重建过）时，之前实例的结束记录看不到；上一次结束早于起点的写明不是这一轮的
	round      incidentRound
	subject    string   // 事件 Pod（实体键）
	containers []string // 同类的依据：事件 Pod 的容器名
	missing    bool     // 事件 Pod 不在现在的快照里，认不出同类
	// incidentsUnknown 这段时间的事件读不出：有没有开事件写不知道
	incidentsUnknown bool
	// incidentsCut 这段时间的事件超过 maxPeerIncidents 起，后面的没有看：没找到的不写「没有事件」
	incidentsCut bool
	total        int
	others       int // 同命名空间里容器名不同的别的 Pod 有几个：不拿来对照，但不能说成没有别的 Pod
	pods         []peerPod
}

type peerPod struct {
	key        string
	node       string
	createdAt  time.Time
	containers []cluster.PodContainerDetail // 与事件 Pod 同名的那几个容器
	incidents  []*database.AIOpsIncident
}

func (p peerPod) troubled() bool {
	if len(p.incidents) > 0 {
		return true
	}
	for _, c := range p.containers {
		if c.RestartCount > 0 || c.LastTerminationReason != "" {
			return true
		}
	}
	return false
}

// collectPeers 按事件的第一个 Pod（根因在前）找同命名空间、同容器名的其他 Pod；事件里没有 Pod 时为 nil
func collectPeers(snap *cluster.ClusterSnapshot, pods []string, incidents []*database.AIOpsIncident) *peerEvidence {
	if len(pods) == 0 {
		return nil
	}
	out := &peerEvidence{subject: pods[0]}
	ns, _, name := aiops.SplitEntityKey(pods[0])
	var self *cluster.Pod
	if snap != nil {
		for i := range snap.Pods {
			if p := &snap.Pods[i]; p.Summary.Namespace == ns && p.Summary.Name == name {
				self = p
			}
		}
	}
	if self == nil {
		out.missing = true
		return out
	}
	names := map[string]bool{}
	for _, c := range self.Containers {
		names[c.Name] = true
		out.containers = append(out.containers, c.Name)
	}
	var peers []peerPod
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != ns || p.Summary.Name == name {
			continue
		}
		var same []cluster.PodContainerDetail
		for _, c := range p.Containers {
			if names[c.Name] {
				same = append(same, c)
			}
		}
		if len(same) == 0 {
			out.others++
			continue
		}
		key := aiops.EntityKey(ns, "pod", p.Summary.Name)
		peers = append(peers, peerPod{key: key, node: p.Summary.NodeName, createdAt: p.Summary.CreatedAt, containers: same, incidents: incidentsOn(incidents, key)})
	}
	sort.SliceStable(peers, func(i, j int) bool {
		if a, b := peers[i].troubled(), peers[j].troubled(); a != b {
			return a
		}
		return peers[i].key < peers[j].key
	})
	out.total = len(peers)
	if len(peers) > maxPeerPods {
		peers = peers[:maxPeerPods]
	}
	out.pods = peers
	return out
}

// incidentsOn 开在这个 Pod 上的事件（根因或主体是它）
func incidentsOn(incidents []*database.AIOpsIncident, podKey string) []*database.AIOpsIncident {
	var out []*database.AIOpsIncident
	for _, inc := range incidents {
		if inc.RootCause == podKey || inc.Subject == podKey {
			out = append(out, inc)
		}
	}
	return out
}

// RenderPeers 「同命名空间同类的其他 Pod」一节；事件里没有 Pod 时为空
func (r *ResourceEvidence) RenderPeers(loc *time.Location) string {
	if r == nil || r.peers == nil {
		return ""
	}
	p := r.peers
	if p.missing {
		return fmt.Sprintf("%s 不在现在的快照里，认不出同类的其他 Pod（这段时间别的副本怎么样不知道）", aiops.DescribeEntity(p.subject))
	}
	ns, _, _ := aiops.SplitEntityKey(p.subject)
	head := fmt.Sprintf("同一个容器名 %s（与 %s 相同），同命名空间 %s 里", strings.Join(p.containers, "、"), aiops.DescribeEntity(p.subject), ns)
	if p.total == 0 {
		text := fmt.Sprintf("同命名空间 %s 里没有同名容器（%s）的其他 Pod", ns, strings.Join(p.containers, "、"))
		if p.others > 0 {
			text += fmt.Sprintf("；别的 Pod 有 %d 个，跑的是别的容器，不拿来对照", p.others)
		}
		return text
	}
	var b strings.Builder
	if p.total > len(p.pods) {
		fmt.Fprintf(&b, "%s共 %d 个，列出 %d 个（有重启、被结束过或开了事件的在前）", head, p.total, len(p.pods))
	} else {
		fmt.Fprintf(&b, "%s共 %d 个（有重启、被结束过或开了事件的在前）", head, p.total)
	}
	noIncident := "没有事件"
	switch {
	case p.incidentsUnknown:
		noIncident = "有没有开事件不知道（这段时间的事件读不出）"
	case p.incidentsCut:
		noIncident = "看过的里面没有它的事件"
		fmt.Fprintf(&b, "；这段时间开的事件超过 %[1]d 起，有没有开事件只看了最近的 %[1]d 起", maxPeerIncidents)
	}
	b.WriteString("：")
	for _, peer := range p.pods {
		b.WriteString("\n- " + peer.render(loc, p.round, noIncident))
	}
	return b.String()
}

// render 一行；noIncident 是没找到它的事件时写的那句。容器重启 0 次、没有上一次结束的记录时只说这个实例上没有，并接上 Pod 的创建时刻（创建晚于 since 时写明之前实例的记录看不到）
func (p peerPod) render(loc *time.Location, round incidentRound, noIncident string) string {
	line := aiops.DescribeEntity(p.key)
	if p.node != "" {
		line += "（节点 " + p.node + "）"
	}
	var parts []string
	noRecord := false
	for _, c := range p.containers {
		s := fmt.Sprintf("容器 %s 当前 %s，重启 %d 次", c.Name, stateText(c), c.RestartCount)
		switch {
		case c.LastTerminationReason != "":
			s += "，上次被结束：" + c.LastTerminationReason
			if c.LastTerminationTime != "" {
				s += " @ " + modeltime.Localize(c.LastTerminationTime, loc)
			}
			s += round.terminationNote(c)
		case aiops.HasNoTerminationRecord(c.RestartCount, c.LastTerminationReason):
			s += "，" + aiops.NoTerminationRecord
			noRecord = true
		default:
			s += "，重启过，但上一次结束的记录里没有原因"
		}
		parts = append(parts, s)
	}
	if noRecord {
		parts = append(parts, modeltime.Localize(aiops.DescribePodInstance(p.createdAt, round.Start, "这一轮起点"), loc))
	}
	line += "：" + strings.Join(parts, "；")
	if len(p.incidents) == 0 {
		return line + "；" + noIncident
	}
	var incs []string
	for _, inc := range p.incidents {
		incs = append(incs, fmt.Sprintf("%s（开立 %s）", inc.ID, modeltime.Stamp(inc.CreatedAt, loc)))
	}
	return line + "；有事件 " + strings.Join(incs, "、")
}

func stateText(c cluster.PodContainerDetail) string {
	if c.State == "" {
		return "未知"
	}
	if c.StateReason != "" {
		return c.State + "(" + c.StateReason + ")"
	}
	return c.State
}
