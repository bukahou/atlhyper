package envcheck

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/machine"
)

// traces 应用的链路：有没有应用把数据发过来
func (c *check) traces() {
	if c.cannotTell(model.EnvironmentTraces) {
		return
	}
	now, known := c.services()
	switch {
	case now > 0:
		c.fine(model.EnvironmentTraces, say(model.EnvTracesOK, "count", now, "known", max(now, known)))
	case known > 0:
		c.fine(model.EnvironmentTraces, say(model.EnvTracesQuiet, "count", known))
	default:
		how := link(model.EnvironmentLinkConnectApps)
		if endpoint := c.otlpEndpoint(); endpoint != "" {
			how.Kind, how.Code = model.EnvironmentHowEnvVar, endpoint
		}
		c.todo(item(model.EnvironmentTraces, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvTracesNone), how, model.EnvTracesMissing))
	}
	c.sampled()
	c.withoutPods()
}

// services 最近一刻钟有链路的服务有几个、最近七天里见过几个（同一个服务几个环境算一个）
func (c *check) services() (now, known int) {
	if c.otel == nil {
		return 0, 0
	}
	type service struct{ namespace, name string }
	recent, seen := map[service]bool{}, map[service]bool{}
	for i := range c.otel.APMServices {
		recent[service{c.otel.APMServices[i].Namespace, c.otel.APMServices[i].Name}] = true
	}
	for _, k := range c.otel.KnownServiceEnvs {
		seen[service{k.Namespace, k.Name}] = true
	}
	for _, w := range c.otel.ServiceWorkloads {
		seen[service{w.Namespace, w.Service}] = true
	}
	return len(recent), len(seen)
}

// sampled 只送来一部分链路的服务：比例认得出的已经乘回去了；认不出的，请求数是收到的，比真的少
func (c *check) sampled() {
	if c.otel == nil {
		return
	}
	metered := model.MeteredIndexOf(c.otel)
	type group struct {
		names   []string
		percent float64
	}
	groups := map[bool]*group{true: {}, false: {}}
	for i := range c.otel.APMServices {
		s := metered.SamplingOf(&c.otel.APMServices[i])
		if s == nil {
			continue
		}
		g := groups[s.Scaled]
		if name := c.otel.APMServices[i].Name; !slices.Contains(g.names, name) {
			g.names = append(g.names, name)
		}
		if g.percent == 0 || s.Percent < g.percent {
			g.percent = s.Percent
		}
	}
	for _, kind := range []struct {
		scaled    bool
		key, code string
	}{{false, model.EnvironmentSampledRaw, model.EnvSampledRawWhy}, {true, model.EnvironmentSampled, model.EnvSampledWhy}} {
		g := groups[kind.scaled]
		if len(g.names) == 0 {
			continue
		}
		slices.Sort(g.names)
		it := item(kind.key, model.ToneWarn, say(model.EnvStateSampled, "percent", g.percent),
			say(kind.code, "services", firstFew(g.names), "count", len(g.names)), link(model.EnvironmentLinkConnectApps), "")
		it.About = map[string]any{"services": firstFew(g.names), "count": len(g.names)}
		c.attention(it)
	}
}

// withoutPods 链路里没有说是哪个 Pod 发的服务：说不出它跑在哪、对不上变更与日志
func (c *check) withoutPods() {
	if c.otel == nil {
		return
	}
	var names []string
	for i := range c.otel.APMServices {
		// 跑在外面的机器上的本来就没有 Pod
		if s := &c.otel.APMServices[i]; !hasPlacement(s) && !machine.IsOutside(s.Namespace) && !slices.Contains(names, s.Name) {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	slices.Sort(names)
	it := item(model.EnvironmentNoPodInfo, model.ToneUnknown, say(model.EnvStateLook), say(model.EnvNoPodInfoWhy, "services", firstFew(names), "count", len(names)),
		link(model.EnvironmentLinkConnectApps), "")
	it.About = map[string]any{"services": firstFew(names), "count": len(names)}
	c.attention(it)
}

func hasPlacement(s *apm.APMService) bool {
	return s.Pod != "" || s.Workload != "" || s.WorkloadName != "" || s.K8sNamespace != ""
}
