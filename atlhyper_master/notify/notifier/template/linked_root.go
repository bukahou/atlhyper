package template

import (
	"strings"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// linkedRootText 这一起归在哪个还没通知过的源头下；没归在谁下面、已经结束的为空串
func linkedRootText(c *wording.Copy, a *alert.Alert) string {
	root := aiops.DescribeEntityIn(c, a.Detail(alert.DetailLinkedRoot))
	if facts := a.SummaryFacts; facts != nil && facts.Behind != nil && facts.Behind.Subject == a.Detail(alert.DetailLinkedRoot) {
		return "" // 前面已经写了背后坏的就是它
	}
	if root == "" || a.Status == alert.StatusResolved {
		return ""
	}
	if facts := a.SummaryFacts; facts != nil && facts.Problem != nil && facts.Problem.OwnFault {
		return wording.Fill(c.Now.NotFrom, "root", root)
	}
	switch how, only := a.Detail(alert.DetailLinkedRoot), a.Detail(alert.DetailLinkedOnlyCaller); {
	case only == alert.OnlyCallerFails:
		return wording.Fill(c.Now.OnlyCallerFails, "root", root)
	case only == alert.OnlyCallerSlow && strings.HasPrefix(how, aiops.EntityKey("", aiops.SharedDatabase, "")):
		return wording.Fill(c.Now.OnlyCallerQuery, "root", root)
	case only == alert.OnlyCallerSlow:
		return wording.Fill(c.Now.OnlyCallerSlow, "root", root)
	}
	return wording.Fill(c.Message.LinkedRoot, "root", root)
}
