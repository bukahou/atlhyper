package envcheck

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const (
	nodeOnly   = "Local" // Service 的 internalTrafficPolicy：只送给本节点上的
	kubeSystem = "kube-system"
)

// stranded 应用把数据发给自己那台节点上的 Agent（otlpEndpoint 那个 Service 只走本节点）时，哪几台节点上没有 Agent：
// 那上面的应用送不出去，自己又看不出来。Windows、虚拟节点装不了；Linux 的多半是端口被占、Pod 一直起不来
func (c *check) stranded() {
	i := slices.IndexFunc(c.Snapshot.Services, func(s cluster.Service) bool {
		return s.Summary.Namespace == c.Snapshot.AgentNamespace && s.Spec.InternalTrafficPolicy == nodeOnly && takesOTLP(&s)
	})
	if i < 0 {
		return
	}
	service := &c.Snapshot.Services[i]
	served, others := map[string]bool{}, map[string]bool{}
	for i := range c.Snapshot.Pods {
		p := &c.Snapshot.Pods[i]
		switch {
		case p.Status.Phase != "Running":
		case p.Summary.Namespace == service.Summary.Namespace && selects(service.Selector, p.Labels):
			served[p.Summary.NodeName] = true
		case p.Summary.Namespace != kubeSystem && p.Summary.Namespace != service.Summary.Namespace:
			others[p.Summary.NodeName] = true
		}
	}
	var without []string
	for i := range c.Snapshot.Nodes {
		if name := c.Snapshot.Nodes[i].Summary.Name; others[name] && !served[name] { // 上面没有别人的 Pod 的，说了也没有用
			without = append(without, name)
		}
	}
	if len(without) == 0 {
		return
	}
	slices.Sort(without)
	it := item(model.EnvironmentAppsStranded, model.ToneWarn, say(model.EnvStateLook), say(model.EnvAppsStrandedWhy, "nodes", firstFew(without), "count", len(without)),
		link(model.EnvironmentLinkConnectApps), "")
	it.About = map[string]any{"nodes": firstFew(without), "count": len(without)}
	c.attention(it)
}

// otlpPort 应用发数据的端口（gRPC）。只给 Agent 自己用的那个 Service 不开它
const otlpPort = 4317

func takesOTLP(s *cluster.Service) bool {
	return slices.ContainsFunc(s.Ports, func(p cluster.ServicePort) bool { return p.Port == otlpPort })
}

func selects(selector, labels map[string]string) bool {
	for key, value := range selector {
		if labels[key] != value {
			return false
		}
	}
	return len(selector) > 0
}
