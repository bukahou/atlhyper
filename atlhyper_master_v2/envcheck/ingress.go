package envcheck

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// ingress 入口的请求：到没到，没到的是没有开、还是这一种还采不到
func (c *check) ingress() {
	if c.cannotTell(model.EnvironmentIngress) {
		return
	}
	entries := entriesOf(c.Snapshot)
	cilium := slices.ContainsFunc(entries, entry.collectable)
	others := slices.DeleteFunc(slices.Clone(entries), entry.collectable)

	if backends := ingressBackends(c.otel); backends > 0 {
		if !cilium { // 说不出是从哪一种来的：别的几种采不采得到也就不说了
			c.fine(model.EnvironmentIngress, say(model.EnvIngressOKPlain, "backends", backends))
			return
		}
		c.fine(model.EnvironmentIngress, say(model.EnvIngressOK, "backends", backends, "kinds", []string{networkCilium}))
		c.otherIngress(model.EnvironmentIngressOther, others)
		return
	}
	switch {
	case c.env == nil:
		c.unknown(model.EnvironmentIngress, say(model.EnvStationOld))
	case cilium:
		c.ciliumMissing()
		c.otherIngress(model.EnvironmentIngressOther, others)
	case len(entries) > 0:
		c.otherIngress(model.EnvironmentIngress, others)
	case slices.Contains(c.env.Unread, cluster.EnvironmentIngressClasses), slices.Contains(c.env.Unread, cluster.EnvironmentGatewayClasses):
		c.unknown(model.EnvironmentIngress, say(model.EnvIngressUnread))
	default:
		c.none(model.EnvironmentIngress, say(model.EnvIngressNone))
	}
}

// ciliumMissing 采得到的那一种没有数据：没有开（或不知道开没开），还是开着没抓到
func (c *check) ciliumMissing() {
	if c.env.Scrapes != nil && c.env.Scrapes.CiliumEnvoy {
		c.attention(item(model.EnvironmentIngress, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvIngressNothing),
			link(model.EnvironmentLinkTrouble), model.EnvIngressMissing))
		return
	}
	c.todo(item(model.EnvironmentIngress, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvIngressOff),
		c.setting("station.collector.scrape.ciliumEnvoy", "true"), model.EnvIngressMissing))
}

// otherIngress 还采不到的那几种：只有从外面探测的结果。⛔ 不教人去开它们的指标，开了也没有人收
func (c *check) otherIngress(key string, others []entry) {
	if len(others) == 0 {
		return
	}
	kinds, controllers := kindsOf(others)
	var why model.Phrase
	switch {
	case len(controllers) == 0 && slices.Equal(kinds, []string{networkCilium}):
		why = say(model.EnvIngressCiliumOnly)
	case len(controllers) == 0:
		why = say(model.EnvIngressNotYet, "kinds", kinds)
	case len(kinds) == 0:
		why = say(model.EnvIngressUnknownKind, "controllers", firstFew(controllers))
	default:
		why = say(model.EnvIngressMixed, "kinds", kinds, "controllers", firstFew(controllers))
	}
	c.attention(item(key, model.ToneUnknown, say(model.EnvStateNotYet), why, nil, model.EnvIngressMissing))
}

// ingressBackends 最近一个月里收到过几个后端的入口数据：这段时间没有请求的也算（样本在，数没有增加）
func ingressBackends(otel *cluster.OTelSnapshot) int {
	if otel == nil {
		return 0
	}
	seen := map[string]bool{}
	for i := range otel.SLOIngress {
		seen[otel.SLOIngress[i].ServiceKey] = true
	}
	for _, w := range otel.SLOWindows {
		if w == nil {
			continue
		}
		for i := range w.Current {
			seen[w.Current[i].ServiceKey] = true
		}
		if w.Coverage != nil {
			for _, key := range w.Coverage.IdleBackends {
				seen[key] = true
			}
		}
	}
	return len(seen)
}

// ingressRetired 社区版 ingress-nginx 2026 年 3 月停止维护：不影响监控，说一声
func (c *check) ingressRetired() {
	if slices.ContainsFunc(entriesOf(c.Snapshot), func(e entry) bool { return e.controller == controllerNginx }) {
		c.attention(item(model.EnvironmentIngressRetired, model.ToneUnknown, say(model.EnvStateHarmless), say(model.EnvRetiredWhy), nil, ""))
	}
}
