package template

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/wording"
)

// linkedRootText 这一起归在哪个还没通知过的源头下；没归在谁下面、已经结束的为空串
func linkedRootText(c *wording.Copy, a *alert.Alert) string {
	root := aiops.DescribeEntityIn(c, a.Detail(alert.DetailLinkedRoot))
	if root == "" || a.Status == alert.StatusResolved {
		return ""
	}
	return wording.Fill(c.Message.LinkedRoot, "root", root)
}
