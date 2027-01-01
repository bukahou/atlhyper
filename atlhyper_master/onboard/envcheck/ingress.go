package envcheck

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// ingressState 采得到的一种入口现在怎么样
type ingressState int

const (
	ingressArrives   ingressState = iota // 收到了
	ingressQuiet                         // 连上了，还没有请求经过
	ingressSwitched                      // 我们这边没有开着抓
	ingressBlocked                       // 找到了它的指标端口，连不上
	ingressNoMetrics                     // 它自己没有开指标
	ingressNoPods                        // 装着，没有找到它的 Pod
	ingressWaiting                       // 刚打开，还没有抓过
)

// ingress 入口的请求：到没到，没到的是我们没有抓、它没有开、还是抓不到
func (c *check) ingress() {
	if c.cannotTell(model.EnvironmentIngress) {
		return
	}
	entries := entriesOf(c.Snapshot)
	backends := ingressBackends(c.otel)
	switch {
	case c.env == nil:
		if len(backends) > 0 {
			c.fine(model.EnvironmentIngress, say(model.EnvIngressOKPlain, "backends", len(backends)))
			return
		}
		c.unknown(model.EnvironmentIngress, say(model.EnvStationOld))
		return
	case c.env.IngressScrapes == nil:
		if len(backends) > 0 {
			c.fine(model.EnvironmentIngress, say(model.EnvIngressOKPlain, "backends", len(backends)))
			return
		}
		c.unknown(model.EnvironmentIngress, say(model.EnvIngressScrapesUnread))
		return
	}
	collectable, others := c.ingressKinds(entries)
	if len(collectable) == 0 && len(others) == 0 {
		switch {
		case slices.Contains(c.env.Unread, cluster.EnvironmentIngressClasses), slices.Contains(c.env.Unread, cluster.EnvironmentGatewayClasses):
			c.unknown(model.EnvironmentIngress, say(model.EnvIngressUnread))
		default:
			c.none(model.EnvironmentIngress, say(model.EnvIngressNone))
		}
		return
	}
	byState := map[ingressState][]string{}
	for _, kind := range collectable {
		state := c.ingressStateOf(kind)
		byState[state] = append(byState[state], kind)
	}
	key := model.EnvironmentIngress // 有问题的几种各占一条，名字只有两个：前一条说了一种，后一条就是「另外那种」
	next := func() string { k := key; key = model.EnvironmentIngressOther; return k }
	for _, state := range []ingressState{ingressSwitched, ingressNoMetrics, ingressBlocked, ingressNoPods} {
		for _, kind := range byState[state] {
			c.ingressTrouble(next(), state, kind)
		}
	}
	c.otherIngress(next, others)
	if kinds := byState[ingressWaiting]; len(kinds) > 0 {
		c.unknown(next(), say(model.EnvIngressWaiting, "kinds", productNames(kinds)))
	}
	if kinds := byState[ingressQuiet]; len(kinds) > 0 {
		c.fine(next(), say(model.EnvIngressQuiet, "kinds", productNames(kinds)))
	}
	if kinds := byState[ingressArrives]; len(kinds) > 0 {
		c.fine(next(), say(model.EnvIngressOK, "backends", len(backends), "kinds", productNames(kinds)))
		c.unknownBackends(backends)
		c.coarseLatency()
	}
}

// ingressKinds 采得到的几种（cluster.Ingress*），与采不到的。真的抓到了的也算在里面：入口的类改了名、没有写类的照样有数
func (c *check) ingressKinds(entries []entry) (collectable []string, others []entry) {
	for _, e := range entries {
		if kind := e.scraped(); kind == "" {
			others = append(others, e)
		} else if !slices.Contains(collectable, kind) {
			collectable = append(collectable, kind)
		}
	}
	for _, s := range c.env.IngressScrapes {
		if s.Backends > 0 && !slices.Contains(collectable, s.Kind) {
			collectable = append(collectable, s.Kind)
		}
	}
	return collectable, others
}

func (c *check) ingressStateOf(kind string) ingressState {
	var s cluster.IngressScrape
	if i := slices.IndexFunc(c.env.IngressScrapes, func(s cluster.IngressScrape) bool { return s.Kind == kind }); i >= 0 {
		s = c.env.IngressScrapes[i]
	}
	pods := ingressPods(c.Snapshot, kind)
	switch scrapes := c.env.Scrapes; {
	case s.Backends > 0:
		return ingressArrives
	case s.Reached > 0:
		return ingressQuiet
	case scrapes != nil && (!scrapes.Ingress || kind == cluster.IngressCilium && !scrapes.CiliumEnvoy):
		return ingressSwitched
	case s.Failed > 0:
		return ingressBlocked
	case len(pods) == 0:
		return ingressNoPods
	case !slices.ContainsFunc(pods, func(p *cluster.Pod) bool { return exposesMetrics(p, kind) }):
		return ingressNoMetrics
	}
	return ingressWaiting
}

// ingressTrouble 一种入口的请求没有收到：为什么、怎么办
func (c *check) ingressTrouble(key string, state ingressState, kind string) {
	kinds := productNames([]string{kind})
	missing := say(model.EnvStateMissing)
	switch state {
	case ingressSwitched:
		setting := c.setting("station.collector.scrape.ingress", "true")
		if c.env.Scrapes.Ingress { // 只关了 Cilium 的那一种
			setting = c.setting("station.collector.scrape.ciliumEnvoy", "auto")
		}
		c.todo(item(key, model.ToneWarn, say(model.EnvStateOff), say(model.EnvIngressOff, "kinds", kinds), setting, model.EnvIngressMissing))
	case ingressNoMetrics:
		c.todo(item(key, model.ToneWarn, missing, say(model.EnvIngressNoMetrics, "kinds", kinds), c.turnOnMetrics(kind), model.EnvIngressMissing))
	case ingressBlocked:
		c.attention(item(key, model.ToneWarn, missing, say(model.EnvIngressBlocked, "kinds", kinds), link(model.EnvironmentLinkIngress), model.EnvIngressMissing))
	case ingressNoPods:
		c.attention(item(key, model.ToneWarn, missing, say(model.EnvIngressNoPods, "kinds", kinds), link(model.EnvironmentLinkIngress), model.EnvIngressMissing))
	}
}

// otherIngress 还采不到的那几种：只有从外面探测的结果。⛔ 不教人去开它们的指标，开了也没有人收
func (c *check) otherIngress(next func() string, others []entry) {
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
	c.attention(item(next(), model.ToneUnknown, say(model.EnvStateNotYet), why, nil, model.EnvIngressMissing))
}

// unknownBackends 入口自己写的后端名，对不上集群里的任何一个服务
func (c *check) unknownBackends(backends []string) {
	names := slices.DeleteFunc(slices.Clone(backends), slo.KnownBackend)
	if len(names) == 0 {
		return
	}
	it := item(model.EnvironmentIngressBackends, model.ToneUnknown, say(model.EnvStateLook), say(model.EnvIngressBackendsWhy, "names", firstFew(names), "count", len(names)),
		link(model.EnvironmentLinkIngress), "")
	it.About = map[string]any{"count": len(names)}
	c.attention(it)
}

// coarseLatency 入口的耗时只分很少几档：P95 是估的
func (c *check) coarseLatency() {
	if c.otel == nil {
		return
	}
	coarse := func(items []slo.IngressSLO) bool {
		return slices.ContainsFunc(items, func(i slo.IngressSLO) bool { return i.LatencyCoarse })
	}
	if !coarse(c.otel.SLOIngress) {
		return
	}
	c.attention(item(model.EnvironmentIngressCoarse, model.ToneUnknown, say(model.EnvStateEstimated), say(model.EnvIngressCoarseWhy), link(model.EnvironmentLinkIngress), ""))
}

// ingressBackends 最近一个月里收到过的入口后端（服务键，排好）：这段时间没有请求的也算（样本在，数没有增加）
func ingressBackends(otel *cluster.OTelSnapshot) []string {
	if otel == nil {
		return nil
	}
	var seen []string
	add := func(keys ...string) {
		for _, k := range keys {
			if !slices.Contains(seen, k) {
				seen = append(seen, k)
			}
		}
	}
	for i := range otel.SLOIngress {
		add(otel.SLOIngress[i].ServiceKey)
	}
	for _, w := range otel.SLOWindows {
		if w == nil {
			continue
		}
		for i := range w.Current {
			add(w.Current[i].ServiceKey)
		}
		if w.Coverage != nil {
			add(w.Coverage.IdleBackends...)
		}
	}
	slices.Sort(seen)
	return seen
}

// ingressRetired 社区版 ingress-nginx 2026 年 3 月停止维护：不影响监控，说一声
func (c *check) ingressRetired() {
	if slices.ContainsFunc(entriesOf(c.Snapshot), func(e entry) bool { return e.controller == controllerNginx }) {
		c.attention(item(model.EnvironmentIngressRetired, model.ToneUnknown, say(model.EnvStateHarmless), say(model.EnvRetiredWhy), nil, ""))
	}
}
