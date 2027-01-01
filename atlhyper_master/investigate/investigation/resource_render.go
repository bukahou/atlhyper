// atlhyper_master_v2/aiops/enricher/resource_render.go
// 资源证据写成给模型的话：时间按显示时区写、带偏移；拿不到的写明拿不到
package investigation

import (
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"
)

// renderNodes 「节点这段时间的资源」一节；没有 Pod / 节点对象时只写网卡断过的节点（都没断过为空）
func (r *resourceEvidence) renderNodes(loc *time.Location) string {
	if r == nil {
		return ""
	}
	listed := map[string]bool{}
	for _, n := range r.nodes {
		listed[n.node] = true
	}
	otherNICs := otherNodeNICDrops(r.snap, listed, r.nodeFrom, r.to, loc)
	if len(r.nodes) == 0 && len(r.pods) == 0 {
		return otherNICs
	}
	var b strings.Builder
	fmt.Fprintf(&b, "节点的时间段：%s – %s（这一轮起点前 %s到后 %s，不晚于现在）\n",
		modeltime.Stamp(r.nodeFrom, loc), modeltime.Stamp(r.to, loc), spanText(nodeLookBefore), spanText(resourceLookAfter))
	for _, n := range r.nodes {
		b.WriteString(n.render(r.nodeFrom, loc))
		b.WriteString(n.programs.render(loc))
		if n.node != "" {
			b.WriteString("- 网卡：" + nicText(n.nics, r.nodeFrom, r.to, loc) + "\n")
		}
	}
	if otherNICs != "" {
		b.WriteString(otherNICs + "\n")
	}
	if len(r.pods) > 0 {
		fmt.Fprintf(&b, "事件 Pod 自己的内存（这一轮起点前后各 %s，%s – %s）：\n", spanText(resourceLookBefore), modeltime.Stamp(r.from, loc), modeltime.Stamp(r.to, loc))
		for _, p := range r.pods {
			b.WriteString("- " + p.render(loc) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// spanText 时长写成「2 小时」「30 分钟」
func spanText(d time.Duration) string {
	if d >= time.Hour && d%time.Hour == 0 {
		return fmt.Sprintf("%d 小时", int(d/time.Hour))
	}
	return fmt.Sprintf("%d 分钟", int(d/time.Minute))
}

// sourceText 这台节点的点从哪来：快照里每分钟一点；用了节点历史时写明哪一段来自它、多久一点；还缺一段时写明缺哪段、为什么
func (n nodeResource) sourceText(from time.Time, loc *time.Location) string {
	var b strings.Builder
	switch {
	case n.historyUntil.IsZero():
		b.WriteString("每分钟一点")
	case n.historyAll:
		fmt.Fprintf(&b, "全部来自节点历史（每 %s一点）", spanText(n.historyStep))
	default:
		fmt.Fprintf(&b, "%s 之前的来自节点历史（每 %s一点），之后的是快照里每分钟一点", modeltime.Stamp(n.historyUntil, loc), spanText(n.historyStep))
	}
	if !n.gapUntil.IsZero() {
		fmt.Fprintf(&b, "；%s – %s 拿不到（%s）", modeltime.Stamp(from, loc), modeltime.Stamp(n.gapUntil, loc), n.gapNote)
	}
	return b.String()
}

func (n nodeResource) render(from time.Time, loc *time.Location) string {
	name := "节点（认不出）"
	if n.node != "" {
		name = "节点 " + n.node
	}
	if len(n.pods) > 0 {
		descs := make([]string, len(n.pods))
		for i, p := range n.pods {
			descs[i] = aiops.DescribeEntity(p)
		}
		name += "（" + strings.Join(descs, "、") + " 在这台节点上）"
	}
	if n.missing != "" {
		return fmt.Sprintf("%s：这台节点这段时间的资源数据拿不到（%s）\n", name, modeltime.Localize(n.missing, loc))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s：共 %d 点（%s – %s）；%s\n", name, n.memAvail.points, modeltime.Stamp(n.memAvail.firstAt, loc), modeltime.Stamp(n.memAvail.lastAt, loc),
		n.sourceText(from, loc))
	approx := func(pct float64) string {
		if n.totalBytes <= 0 {
			return ""
		}
		return "（约 " + memoryText(float64(n.totalBytes)*pct/100) + "）"
	}
	m := n.memAvail
	arrow := " → "
	if n.totalBytes > 0 {
		arrow = "→ " // 前面是全角括号
	}
	fmt.Fprintf(&b, "- 可用内存：起 %.1f%%%s%s止 %.1f%%%s；最低 %.1f%%（%s）、最高 %.1f%%（%s）；%s\n",
		m.first, approx(m.first), arrow, m.last, approx(m.last), m.min, modeltime.Stamp(m.minAt, loc), m.max, modeltime.Stamp(m.maxAt, loc), m.trend)
	c := n.cpu
	fmt.Fprintf(&b, "- CPU 使用率：起 %.1f%% → 止 %.1f%%；最低 %.1f%%（%s）、最高 %.1f%%（%s）；%s\n",
		c.first, c.last, c.min, modeltime.Stamp(c.minAt, loc), c.max, modeltime.Stamp(c.maxAt, loc), c.trend)
	return b.String()
}

func (p podMemory) render(loc *time.Location) string {
	name := aiops.DescribeEntity(p.pod)
	switch {
	case p.unwired:
		return name + "：这份上下文里没有 Pod 的内存曲线（没有接上）"
	case p.failed:
		return name + "：读这个 Pod 的内存曲线失败（这段时间的内存走势不知道）"
	case p.empty:
		return name + "：这个 Pod 没有内存曲线（没采到），它这段时间的内存走势不知道"
	}
	s := p.sum
	line := fmt.Sprintf("%s：内存起 %s → 止 %s；最低 %s（%s）、最高 %s（%s）；%s", name, memoryText(s.first), memoryText(s.last),
		memoryText(s.min), modeltime.Stamp(s.minAt, loc), memoryText(s.max), modeltime.Stamp(s.maxAt, loc), s.trend)
	if p.limit != nil {
		line += "；上限 " + memoryText(*p.limit)
	}
	if p.maxRatio != nil {
		line += fmt.Sprintf("，最高占上限 %.1f%%", *p.maxRatio)
	}
	return line
}

// memoryText 给模型的内存读数：不到 1 GiB 写整数 MiB（GiB 一位小数会把 128 MiB 一类的小容器都写成 0.1 GiB、几十 MiB 写成 0.0 GiB），
// 1 GiB 及以上写 GiB 一位小数；同一行里的用量与上限都经它，单位规则一致
func memoryText(bytes float64) string {
	if mib := math.Round(bytes / (1 << 20)); mib < 1024 {
		return fmt.Sprintf("%.0f MiB", mib)
	}
	return fmt.Sprintf("%.1f GiB", bytes/(1<<30))
}
