package template

import (
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/wording"
)

// itemKindText 这一条的变化怎么说：人认作了新的平时的也是「结束」，但不是恢复；合成一件的又牵连进来几个，不是变重
func itemKindText(c *wording.Copy, item *Item) string {
	if facts := item.Alert.SummaryFacts; item.Kind == alert.KindResolved && facts != nil && facts.Code == alert.SummaryNewUsual {
		return KindText(c, alert.Kind(alert.SummaryNewUsual))
	}
	if item.Kind == alert.KindEscalated && item.Alert.SummaryFacts.NewlyJoined() {
		return KindText(c, "joined")
	}
	return KindText(c, item.Kind)
}
