package changes

import "strings"

// describeOrigin 来源那一行；指令、方案、设置的修改与没有来源的（含作业认不出谁起的 none）不写
func describeOrigin(kind, origin, actor string, d describedDetail) string {
	switch kind {
	case KindCommand, KindPlanExecuted, KindPlanRolledBack, KindSettingChanged:
		return ""
	}
	if origin == "" || origin == OriginNone {
		return ""
	}
	text := textOr(originText, origin)
	switch {
	case origin == OriginArgoCD && d.ArgoApp != "":
		if d.ArgoAutomated != nil && *d.ArgoAutomated {
			text = fill(phrases["argoAuto"], "app", d.ArgoApp)
		} else if d.ArgoAutomated != nil {
			text = fill(phrases["argoManual"], "app", d.ArgoApp)
		}
		if d.ArgoRevision != "" {
			text = fill(phrases["argoRevision"], "sync", text, "revision", d.ArgoRevision)
		}
	case d.Client != "":
		text = fill(phrases["originClient"], "origin", text, "client", d.Client)
	case len(d.Clients) > 0:
		text = fill(phrases["originClients"], "origin", text, "clients", strings.Join(d.Clients, "、"))
	}
	if actor != "" {
		text = fill(phrases["originBy"], "origin", text, "actor", actor)
	}
	return fill(phrases["originLabel"], "origin", text)
}
