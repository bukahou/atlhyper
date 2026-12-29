// traefik_names.go Traefik 的指标里后端叫什么名字，照它的源码逐个拼出来，再与指标里的比（⛔ 不去拆：几段都可能带横线）。
//
// 拼法（v2.11、v3.0–v3.8 的 pkg/provider/kubernetes）：
//
//	Ingress        <命名空间>-<服务>-<端口>@kubernetes（另一个兼容 ingress-nginx 注解的提供方拼法相同）；没有规则、只有默认后端的叫 default-backend
//	IngressRoute   一条规则只有一个服务时 <命名空间>-<IngressRoute>-<规则原文的摘要>@kubernetescrd，里面没有服务名；
//	               几个服务分流量、或经 TraefikService 转的，各是 <命名空间>-<服务>-<端口>
//	               打开 safeNaming（3.8 起）后用下划线连，下划线不会出现在 K8s 的名字里，能直接拆
//	Gateway API    3.0 及以前 <命名空间>-<服务>-<端口>，3.1–3.7 中间多一个 http 或 grpc，
//	               3.8 起 httproute-<命名空间>-<HTTPRoute>-gw-…-svc-<后端的命名空间>-<服务>-<第几个后端>
package k8s

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// traefikNames 见 repository.BackendNames
type traefikNames struct {
	ingress, crd, gateway nameIndex
	routes                []ingressRoute
	httpRoutes            []httpRouteBackends
}

// httpRouteBackends 一条 HTTPRoute 与它各条规则里的后端（按次序）
type httpRouteBackends struct {
	namespace, name string
	backends        []indexedBackend
}

type indexedBackend struct {
	namespace, name string
	index           int // 在那条规则里是第几个
}

// newTraefikNames 先认路由里真的写着的后端，再拿集群里全部服务补：分流量的、删掉路由之后剩下的数，只有服务对得上
func newTraefikNames(services []cluster.Service, ingresses []cluster.Ingress, routes []ingressRoute, httpRoutes []httpRouteBackends) *traefikNames {
	n := &traefikNames{ingress: nameIndex{}, crd: nameIndex{}, gateway: nameIndex{}, routes: routes, httpRoutes: httpRoutes}
	n.addIngresses(ingresses)
	for _, r := range routes {
		n.addIngressRoute(r)
	}
	ports, bare, gateway := nameIndex{}, nameIndex{}, nameIndex{}
	for i := range services {
		s := &services[i]
		key := slomodel.ServiceKey(s.Summary.Namespace, s.Summary.Name)
		bare.add(joined(s.Summary.Namespace, s.Summary.Name), key)
		for _, p := range s.Ports {
			number := strconv.Itoa(int(p.Port))
			ports.add(joined(s.Summary.Namespace, s.Summary.Name, number), key)
			if p.Name != "" {
				ports.add(joined(s.Summary.Namespace, s.Summary.Name, p.Name), key)
			}
			gateway.add(joined(s.Summary.Namespace, s.Summary.Name, number), key)
			gateway.add(joined(s.Summary.Namespace, s.Summary.Name, "http", number), key)
			gateway.add(joined(s.Summary.Namespace, s.Summary.Name, "grpc", number), key)
		}
	}
	n.ingress.merge(ports)
	n.crd.merge(ports)
	n.crd.merge(bare)
	n.gateway.merge(gateway)
	return n
}

func (n *traefikNames) addIngresses(ingresses []cluster.Ingress) {
	for i := range ingresses {
		ing := &ingresses[i]
		add := func(name func(port string) string, b *cluster.IngressBackend) {
			if b == nil || b.Service == nil || b.Service.Name == "" {
				return
			}
			port := b.Service.PortName
			if port == "" {
				port = strconv.Itoa(int(b.Service.PortNumber))
			}
			n.ingress.add(name(port), slomodel.ServiceKey(ing.Summary.Namespace, b.Service.Name))
		}
		for _, rule := range ing.Spec.Rules {
			for _, p := range rule.Paths {
				add(func(port string) string { return joined(ing.Summary.Namespace, p.Backend.Service.Name, port) }, p.Backend)
			}
		}
		if len(ing.Spec.Rules) == 0 {
			add(func(string) string { return "default-backend" }, ing.Spec.DefaultBackend)
		}
	}
}

func (n *traefikNames) addIngressRoute(r ingressRoute) {
	for index, rule := range r.rules {
		if len(rule.services) == 1 && !rule.services[0].other {
			key := rule.services[0].key()
			n.crd.add(joined(r.namespace, r.name, digest(rule.match)), key)
			n.crd.add(strings.Join([]string{r.namespace, r.name, strconv.Itoa(index), "lb"}, "_"), key)
		}
		if len(rule.services) > 1 {
			for _, s := range rule.services {
				if !s.other {
					n.crd.add(joined(s.namespace, s.name, s.port), s.key())
				}
			}
		}
	}
}

// ServiceOf 见 repository.BackendNames
func (n *traefikNames) ServiceOf(backend string) (string, bool) {
	name, provider, ok := cutLast(backend, "@")
	if !ok {
		return "", false
	}
	switch provider {
	case "kubernetes", "kubernetesingressnginx":
		return n.ingress.find(name)
	case "kubernetescrd":
		if strings.Contains(name, "_") {
			return n.safelyNamed(name)
		}
		if key, ok := n.crd[name]; ok {
			return key, key != ambiguous
		}
		return n.earlierRule(name)
	case "kubernetesgateway":
		if key, ok := n.gateway[name]; ok {
			return key, key != ambiguous
		}
		return n.httpRouteBackend(name)
	}
	return "", false // 写在文件里的、别的平台的：不在这个集群里
}

func (i nameIndex) find(name string) (string, bool) {
	key, ok := i[name]
	return key, ok && key != ambiguous
}

// safelyNamed 用下划线连的：只有一个服务的由索引认；分流量的末尾三段就是后端的命名空间、服务、端口
func (n *traefikNames) safelyNamed(name string) (string, bool) {
	if key, ok := n.crd[name]; ok {
		return key, key != ambiguous
	}
	parts := strings.Split(name, "_")
	if len(parts) < 6 {
		return "", false
	}
	return slomodel.ServiceKey(parts[len(parts)-3], parts[len(parts)-2]), true
}

var ruleDigest = regexp.MustCompile(`^(.+)-[0-9a-f]{20}$`)

// earlierRule 规则改过之后，以前的数带的是旧规则的摘要：摘要对不上，但看得出是哪个 IngressRoute。它现在只转给一个服务时就是那一个
func (n *traefikNames) earlierRule(name string) (string, bool) {
	m := ruleDigest.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	var found []string
	for _, r := range n.routes {
		if joined(r.namespace, r.name) != m[1] {
			continue
		}
		for _, rule := range r.rules {
			for _, s := range rule.services {
				if s.other {
					return "", false
				}
				found = appendNew(found, s.key())
			}
		}
	}
	return only(found)
}

// httpRouteBackend 3.8 起的写法：开头是哪条 HTTPRoute，结尾是哪个后端，中间的网关与摘要不用认
func (n *traefikNames) httpRouteBackend(name string) (string, bool) {
	var found []string
	for _, r := range n.httpRoutes {
		if !strings.HasPrefix(name, joined("httproute", r.namespace, r.name)+"-gw-") {
			continue
		}
		for _, b := range r.backends {
			if strings.HasSuffix(name, fmt.Sprintf("-svc-%s-%s-%d", b.namespace, b.name, b.index)) {
				found = appendNew(found, slomodel.ServiceKey(b.namespace, b.name))
			}
		}
	}
	return only(found)
}

func appendNew(list []string, item string) []string {
	if slices.Contains(list, item) {
		return list
	}
	return append(list, item)
}

func only(found []string) (string, bool) {
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// joined 几段连起来，字母与数字以外的都换成一条横线（连着几个只算一条），空的一段不占位置
func joined(parts ...string) string {
	return strings.Join(strings.FieldsFunc(strings.Join(parts, "-"), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) }), "-")
}

// digest 规则原文的摘要，取前十个字节
func digest(rule string) string {
	sum := sha256.Sum256([]byte(rule))
	return fmt.Sprintf("%x", sum[:10])
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}
