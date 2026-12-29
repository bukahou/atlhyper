package envcheck

import (
	"slices"
	"strings"

	"AtlHyper/model_v3/cluster"
)

// 认得出的入口：IngressClass / GatewayClass 写着的控制器 → 产品名。控制器名是各家自己定的标准字段，不看类的名字
var ingressControllers = map[string]string{
	controllerNginx:                                 "ingress-nginx",
	"nginx.org/ingress-controller":                  "F5 NGINX",
	controllerTraefik:                               "Traefik",
	controllerTraefikGateway:                        "Traefik",
	"cilium.io/ingress-controller":                  "Cilium",
	controllerCiliumGateway:                         "Cilium",
	"gateway.envoyproxy.io/gatewayclass-controller": "Envoy Gateway",
	"istio.io/ingress-controller":                   "Istio",
	"istio.io/gateway-controller":                   "Istio",
	"haproxy.org/ingress-controller":                "HAProxy",
	"haproxy-ingress.github.io/controller":          "HAProxy",
	"ingress-controllers.konghq.com/kong":           "Kong",
	"konghq.com/kic-gateway-controller":             "Kong",
	"projectcontour.io/gateway-controller":          "Contour",
	"apisix.apache.org/apisix-ingress-controller":   "APISIX",
	"gateway.nginx.org/nginx-gateway-controller":    "NGINX Gateway Fabric",
	"ingress.k8s.aws/alb":                           "AWS Load Balancer Controller",
	"networking.gke.io/gateway":                     "GKE Gateway",
	"azure/application-gateway":                     "Azure Application Gateway",
}

const (
	controllerNginx          = "k8s.io/ingress-nginx"
	controllerTraefik        = "traefik.io/ingress-controller"
	controllerTraefikGateway = "traefik.io/gateway-controller"
	controllerCiliumGateway  = "io.cilium/gateway-controller"
)

// notEntries 写在 GatewayClass 里、但不是给外面进来的请求用的
var notEntries = []string{"istio.io/mesh-controller", "istio.io/unmanaged-gateway"}

// entry 一种入口
type entry struct {
	controller string
	kind       string // 产品名；认不出为空串
}

// scraped 采集器认得出的是哪一种（cluster.Ingress*）；采不到的为空串
func (e entry) scraped() string {
	switch e.controller {
	case controllerNginx:
		return cluster.IngressNginx
	case controllerTraefik, controllerTraefikGateway:
		return cluster.IngressTraefik
	case controllerCiliumGateway:
		return cluster.IngressCilium
	}
	return ""
}

// entriesOf 这个集群的入口是哪几种：真有路由写着用它的，加上默认的那一种；一条路由都没有时是装着的全部。
// Istio、云厂商会顺带建好几种类，没有用到的不说成「入口是它」
func entriesOf(snap *cluster.ClusterSnapshot) []entry {
	env := snap.Environment
	if env == nil {
		return nil
	}
	var installed, used []entry
	add := func(list *[]entry, controller string) {
		if slices.Contains(notEntries, controller) || slices.ContainsFunc(*list, func(e entry) bool { return e.controller == controller }) {
			return
		}
		*list = append(*list, entry{controller: controller, kind: ingressControllers[controller]})
	}
	for _, c := range env.IngressClasses {
		add(&installed, c.Controller)
		if c.Default || slices.ContainsFunc(snap.Ingresses, func(i cluster.Ingress) bool { return ingressClassOf(&i) == c.Name }) {
			add(&used, c.Controller)
		}
	}
	for _, c := range env.GatewayClasses {
		add(&installed, c.Controller)
		if slices.ContainsFunc(snap.Gateways, func(g cluster.Gateway) bool { return g.ClassName == c.Name }) {
			add(&used, c.Controller)
		}
	}
	if len(used) > 0 {
		return used
	}
	return installed
}

func ingressClassOf(i *cluster.Ingress) string {
	if i.Spec.IngressClassName != "" {
		return i.Spec.IngressClassName
	}
	return i.Summary.IngressClass
}

// kindsOf 认得出的产品名（去重，按出现的次序）与认不出的控制器名
func kindsOf(entries []entry) (kinds, unknown []string) {
	for _, e := range entries {
		switch {
		case e.kind == "":
			unknown = append(unknown, e.controller)
		case !slices.Contains(kinds, e.kind):
			kinds = append(kinds, e.kind)
		}
	}
	return kinds, unknown
}

// 网格：装了会多出自己的一组接口。只装了接口、没有东西在跑的（卸载后留下的）不算，见 meshOf
var meshes = []struct {
	name   string
	groups []string
	// parts 控制面的 app.kubernetes.io/part-of、app 或 linkerd 自己的标签里会有的
	parts []string
}{
	{"Istio", []string{"networking.istio.io", "security.istio.io"}, []string{"istio", "istiod"}},
	{"Linkerd", []string{"linkerd.io", "policy.linkerd.io"}, []string{"Linkerd", "linkerd", "destination"}},
	{"Consul", []string{"consul.hashicorp.com"}, []string{"consul"}},
	{"Kuma", []string{"kuma.io"}, []string{"kuma", "kuma-control-plane"}},
}

// smiSuffix 网格的一套通用接口（SMI），好几家都实现：只有它时说不出是哪一家
const smiSuffix = ".smi-spec.io"

// meshOf 装着哪几种网格；unknown = 有网格的通用接口，认不出是哪一家
func meshOf(snap *cluster.ClusterSnapshot) (kinds []string, unknown bool) {
	groups := snap.Environment.APIGroups
	for _, m := range meshes {
		if slices.ContainsFunc(m.groups, func(g string) bool { return slices.Contains(groups, g) }) && runs(snap, m.parts) {
			kinds = append(kinds, m.name)
		}
	}
	smi := slices.ContainsFunc(groups, func(g string) bool { return strings.HasSuffix(g, smiSuffix) })
	return kinds, smi && len(kinds) == 0
}

// runs 有没有 Pod 带着这几个名字之一
func runs(snap *cluster.ClusterSnapshot, parts []string) bool {
	return slices.ContainsFunc(snap.Pods, func(p cluster.Pod) bool {
		for _, key := range []string{"app.kubernetes.io/part-of", "app.kubernetes.io/name", "app", "linkerd.io/control-plane-component"} {
			if v := p.Labels[key]; v != "" && slices.Contains(parts, v) {
				return true
			}
		}
		return false
	})
}

// 网络插件：有自己的接口组，或把自己的数记在节点的注解上
var networks = []struct {
	name                string
	groups, annotations []string
}{
	{networkCilium, []string{"cilium.io"}, nil},
	{"Calico", []string{"crd.projectcalico.org", "projectcalico.org"}, []string{"projectcalico.org"}},
	{"Flannel", nil, []string{"flannel.alpha.coreos.com"}},
	{"kube-router", nil, []string{"kube-router.io"}},
	{"Antrea", []string{"crd.antrea.io"}, nil},
	{"Kube-OVN", []string{"kubeovn.io"}, nil},
	{"OVN-Kubernetes", []string{"k8s.ovn.org"}, nil},
	{"Weave Net", nil, []string{"weave.works"}},
	{"Amazon VPC CNI", []string{"crd.k8s.amazonaws.com", "vpcresources.k8s.aws"}, nil},
}

const networkCilium = "Cilium"

// networkOf 网络插件的名字；认不出为空串
func networkOf(env *cluster.Environment) string {
	has := func(list, want []string) bool {
		return slices.ContainsFunc(want, func(w string) bool { return slices.Contains(list, w) })
	}
	for _, n := range networks {
		if has(env.APIGroups, n.groups) || has(env.NodeAnnotations, n.annotations) {
			return n.name
		}
	}
	return ""
}

// 机器是哪一类：Agent 只装在 Linux 上；不是真的机器（按 Pod 计费的）上什么都装不了
type nodeKind int

const (
	nodeLinux nodeKind = iota
	nodeWindows
	nodeVirtual
)

func nodeKindOf(n *cluster.Node) nodeKind {
	switch {
	case n.Info.OperatingSystem == "windows", n.Labels["kubernetes.io/os"] == "windows":
		return nodeWindows
	case n.Labels["eks.amazonaws.com/compute-type"] == "fargate", n.Labels["type"] == "virtual-kubelet":
		return nodeVirtual
	}
	return nodeLinux
}

func nodeNames(snap *cluster.ClusterSnapshot, kind nodeKind) []string {
	var out []string
	for i := range snap.Nodes {
		if nodeKindOf(&snap.Nodes[i]) == kind {
			out = append(out, snap.Nodes[i].Summary.Name)
		}
	}
	slices.Sort(out)
	return out
}
