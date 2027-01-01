// atlhyper_master_v2/aiops/statemachine/root.go
// 事件的源头：开始出问题最早的那个成员
package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// followRoot 事件的根因实体（故障链的源头）跟着本轮的领头走，但只在领头「开始出问题更早」时才换：
//   - 还没有源头：取本轮带风险的领头
//   - 领头就是源头：源头开始出问题的时刻取更早的那个
//   - 领头是别的成员：它开始出问题的时刻早于源头才换；源头的时刻不知道时不换
//
// 健康的成员（风险为 0）不当源头。滚动更新新起的 Pod 开始出问题一定晚于源头，所以取代不了它
func followRoot(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk, now time.Time) {
	lead := risk.Lead
	if lead == nil || lead.RFinal <= 0 {
		return
	}
	onset := onsetOf(lead, now)
	switch {
	case entry.RootCause == "":
		entry.RootCause, entry.RootOnset = lead.EntityKey, onset
	case lead.EntityKey == entry.RootCause:
		if entry.RootOnset == 0 || onset < entry.RootOnset {
			entry.RootOnset = onset
		}
	case entry.RootOnset != 0 && onset < entry.RootOnset:
		entry.RootCause, entry.RootOnset = lead.EntityKey, onset
	}
}

// onsetOf 成员开始出问题的时刻：风险评分器记下的首次异常；没有（风险只来自依赖传播）时算作现在
func onsetOf(member *aiops.EntityRisk, now time.Time) int64 {
	if member.FirstAnomaly > 0 {
		return member.FirstAnomaly
	}
	return now.Unix()
}
