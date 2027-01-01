// atlhyper_master_v2/aiops/enricher/resource_nic.go
// 调查上下文的节点网卡：这段时间断过没有。断几秒又连上时内存、CPU、节点就绪都看不出来，只有内核的载波计数留得下痕迹
package enricher

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

const (
	maxNICDropTimes  = 5 // 一块网卡最多写几个断开的时刻（最近的）
	maxOtherNICNodes = 5 // 「其他节点」最多写几台
	// nicCoverSlack 数据比时间段起点晚这么久以内算盖住了
	nicCoverSlack = 10 * time.Minute
)

// nodeNICs 快照里这台节点的网卡；没有快照、没有这台节点时为 nil（写不知道）
func nodeNICs(snap *cluster.ClusterSnapshot, node string) []metrics.NodeNetwork {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	for i := range snap.OTel.MetricsNodes {
		if snap.OTel.MetricsNodes[i].NodeName == node {
			return snap.OTel.MetricsNodes[i].Networks
		}
	}
	return nil
}

// nicDropsText 这段时间断过的各网卡「eno1 断过 N 次（时刻……）」；verb 是网卡名后面、「断过」前面的话。没有断过的为空串
func nicDropsText(nics []metrics.NodeNetwork, from, to time.Time, verb string, loc *time.Location) string {
	var parts []string
	for _, n := range nics {
		drops := n.Carrier.DropsWithin(from, to)
		if len(drops) == 0 || !metrics.PhysicalNIC(n.Interface) {
			continue
		}
		times := 0
		for _, d := range drops {
			times += d.Times
		}
		var at []string
		for _, d := range drops[max(0, len(drops)-maxNICDropTimes):] {
			if d.Loose() {
				at = append(at, modeltime.Stamp(d.After, loc)+" – "+modeltime.Stamp(d.At, loc)+" 之间")
			} else {
				at = append(at, modeltime.Stamp(d.At, loc))
			}
		}
		more := ""
		if len(drops) > maxNICDropTimes {
			more = fmt.Sprintf("，只列最近 %d 个时刻", maxNICDropTimes)
		}
		text := fmt.Sprintf("%s %s断过 %d 次（%s%s）", n.Interface, verb, times, strings.Join(at, "、"), more)
		if n.Carrier.DownSince != nil {
			text += "，到现在还没连回来"
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "；")
}

// nicText 一台节点的网卡这段时间断过没有：断过写几次、什么时候；没断过、数据盖不住、不知道各有说法。
// 没在用的网卡（没连上、也没断过）不提
func nicText(nics []metrics.NodeNetwork, from, to time.Time, loc *time.Location) string {
	if text := nicDropsText(nics, from, to, "在这段时间", loc); text != "" {
		return text
	}
	known, since := false, time.Time{}
	for _, n := range nics {
		if !metrics.PhysicalNIC(n.Interface) || (!n.Up && n.Carrier != nil) {
			continue
		}
		if n.Carrier == nil || n.Carrier.From.After(to) {
			known = false
			break
		}
		known = true
		if n.Carrier.From.After(since) {
			since = n.Carrier.From
		}
	}
	switch {
	case !known:
		return "这段时间断没断过不知道（没有网卡断开的数据）"
	case since.After(from.Add(nicCoverSlack)):
		return modeltime.Stamp(since, loc) + " 起没断过，更早的没有数据、不知道"
	}
	return "这段时间没断过"
}

// otherNodeNICDrops 不在 listed 里、这段时间网卡断过的节点；都没断过为空串
func otherNodeNICDrops(snap *cluster.ClusterSnapshot, listed map[string]bool, from, to time.Time, loc *time.Location) string {
	if snap == nil || snap.OTel == nil {
		return ""
	}
	var parts []string
	total := 0
	for i := range snap.OTel.MetricsNodes {
		n := &snap.OTel.MetricsNodes[i]
		if listed[n.NodeName] {
			continue
		}
		if text := nicDropsText(n.Networks, from, to, "", loc); text != "" {
			if total++; total <= maxOtherNICNodes {
				parts = append(parts, n.NodeName+" 的 "+text)
			}
		}
	}
	if total == 0 {
		return ""
	}
	out := "这段时间网卡断过的节点："
	if len(listed) > 0 {
		out = "这段时间网卡断过的其他节点："
	}
	out += strings.Join(parts, "；")
	if total > maxOtherNICNodes {
		out += fmt.Sprintf("；另有 %d 台", total-maxOtherNICNodes)
	}
	return out
}
