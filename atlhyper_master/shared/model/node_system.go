package model

// SystemTroubles 连接跟踪表快满、系统时钟没在对时：说的是现在，好了就没有；都正常、没读到时为空。
// 节点表、节点与机器的结论都看这一份
func (v *NodeMetricsView) SystemTroubles() []ViewStatus {
	out := []ViewStatus{}
	if lv := v.Levels.Conntrack; v.ConntrackUsagePct != nil && (lv == HardwareWarn || lv == HardwareCrit) {
		out = append(out, ViewStatus{Tone: ToneOfLevel(lv), Code: NodeStatusConntrack})
	}
	if lv := v.Levels.TimeSync; lv == HardwareWarn || lv == HardwareCrit { // 检测照常，只是写的时刻不准
		out = append(out, ViewStatus{Tone: ToneWarn, Code: NodeStatusClock})
	}
	return out
}
