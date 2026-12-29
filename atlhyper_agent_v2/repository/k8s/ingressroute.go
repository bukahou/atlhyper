// ingressroute.go Traefik 自己的路由（IngressRoute）：与 Ingress、HTTPRoute 并列的第三种来源。
//
// 用 Traefik 的人大多直接写它，不写标准的 Ingress。只读域名、转给谁与要不要 TLS，用 dynamic client：不为几个字段引入它的类型库。
package k8s

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"AtlHyper/common/logger"
	slomodel "AtlHyper/model_v3/slo"
)

// 新旧两个接口组：3.x 只剩前一个，2.x 的旧资源在后一个里
var (
	ingressRouteGVR       = schema.GroupVersionResource{Group: "traefik.io", Version: "v1alpha1", Resource: "ingressroutes"}
	legacyIngressRouteGVR = schema.GroupVersionResource{Group: "traefik.containo.us", Version: "v1alpha1", Resource: "ingressroutes"}
)

var ingressRouteLog = logger.Module("IngressRoute")

// ingressRoute 一个 IngressRoute 里用得上的
type ingressRoute struct {
	namespace, name string
	tls             bool
	entryPoints     []string
	rules           []ingressRouteRule
}

// ingressRouteRule 一条规则：match 是原文（它的后端名由原文算出来，见 traefikNames）
type ingressRouteRule struct {
	match    string
	services []ingressRouteService
}

// ingressRouteService 转给谁；other = 不是 K8s 的 Service（TraefikService，或带 @ 指着别处的），只知道有，不知道是哪几个服务
type ingressRouteService struct {
	namespace, name, port string
	other                 bool
}

// absentFor 没装的接口组隔多久再问一次：每一轮快照都要读路由，绝大多数集群没有它
const absentFor = 5 * time.Minute

// ingressRouteReader 读 IngressRoute，记着哪个接口组没有
type ingressRouteReader struct {
	mu     sync.Mutex
	absent map[string]time.Time
	now    func() time.Time
}

func newIngressRouteReader() *ingressRouteReader {
	return &ingressRouteReader{absent: map[string]time.Time{}, now: time.Now}
}

// list 全集群的 IngressRoute。没装这种资源的集群为空；没有读权限时也按没有算（隔一阵说一次）：
// 只升级了程序、权限还是旧的那一份时，⛔ 不能因此连别的两种路由一起丢掉
func (r *ingressRouteReader) list(ctx context.Context, dyn dynamic.Interface) ([]ingressRoute, error) {
	var out []ingressRoute
	for _, gvr := range []schema.GroupVersionResource{ingressRouteGVR, legacyIngressRouteGVR} {
		if r.isAbsent(gvr.Group) {
			continue
		}
		list, err := dyn.Resource(gvr).Namespace("").List(ctx, metav1.ListOptions{})
		switch {
		case err == nil:
			for i := range list.Items {
				out = append(out, parseIngressRoute(&list.Items[i]))
			}
		case apierrors.IsNotFound(err), meta.IsNoMatchError(err):
			r.markAbsent(gvr.Group)
		case apierrors.IsForbidden(err):
			r.markAbsent(gvr.Group)
			ingressRouteLog.Debug("没有读 IngressRoute 的权限：装着 Traefik 的话，它自己的路由里的域名认不出来", "group", gvr.Group)
		default:
			return nil, fmt.Errorf("list ingressroutes.%s: %w", gvr.Group, err)
		}
	}
	return out, nil
}

func (r *ingressRouteReader) isAbsent(group string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.absent[group]
	return ok && r.now().Sub(at) < absentFor
}

func (r *ingressRouteReader) markAbsent(group string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.absent[group] = r.now()
}

func parseIngressRoute(u *unstructured.Unstructured) ingressRoute {
	out := ingressRoute{namespace: u.GetNamespace(), name: u.GetName()}
	_, out.tls, _ = unstructured.NestedFieldNoCopy(u.Object, "spec", "tls")
	out.entryPoints, _, _ = unstructured.NestedStringSlice(u.Object, "spec", "entryPoints")
	routes, _, _ := unstructured.NestedSlice(u.Object, "spec", "routes")
	for _, r := range routes {
		route, ok := r.(map[string]any)
		if !ok {
			continue
		}
		var rule ingressRouteRule
		rule.match, _, _ = unstructured.NestedString(route, "match")
		services, _, _ := unstructured.NestedSlice(route, "services")
		for _, s := range services {
			if service, ok := s.(map[string]any); ok {
				rule.services = append(rule.services, parseIngressRouteService(service, out.namespace))
			}
		}
		out.rules = append(out.rules, rule)
	}
	return out
}

func parseIngressRouteService(s map[string]any, routeNamespace string) ingressRouteService {
	out := ingressRouteService{namespace: refNamespace(s, routeNamespace)}
	out.name, _, _ = unstructured.NestedString(s, "name")
	kind, _, _ := unstructured.NestedString(s, "kind")
	out.other = out.name == "" || (kind != "" && kind != "Service") || strings.Contains(out.name, "@")
	switch port := s["port"].(type) { // 端口可以写号码，也可以写名字
	case string:
		out.port = port
	case int64:
		out.port = strconv.FormatInt(port, 10)
	case float64:
		out.port = strconv.FormatInt(int64(port), 10)
	}
	return out
}

func (s ingressRouteService) key() string { return slomodel.ServiceKey(s.namespace, s.name) }

// entries 一条规则一项：它写的域名 → 它转给的服务。没写域名的（只按路径）没有对外地址可说，不列
func (r ingressRoute) entries() []RouteEntry {
	var out []RouteEntry
	for _, rule := range r.rules {
		hosts := hostsInRule(rule.match)
		if len(hosts) == 0 {
			continue
		}
		e := RouteEntry{Hostnames: hosts, PlainHTTP: r.plainHTTP()}
		for _, s := range rule.services {
			if key := s.key(); !s.other && !slices.Contains(e.Backends, key) {
				e.Backends = append(e.Backends, key)
			}
		}
		out = append(out, e)
	}
	return out
}

// plainHTTP 没有写 tls，并且只挂在叫 web 的入口上（官方安装包里不加密的那一个）。没写挂在哪里的是全部入口都挂，分不清
func (r ingressRoute) plainHTTP() bool {
	return !r.tls && len(r.entryPoints) > 0 && !slices.ContainsFunc(r.entryPoints, func(e string) bool { return e != "web" })
}

// hostsInRule 匹配规则里写着的域名（小写，去重）。规则的写法是 Go 的表达式（Traefik 自己也是用 go/parser 解析的）：
// Host(`a.example.com`) && PathPrefix(`/api`)；2.x 还可以一次写几个，或写成 HostHeader。
// 取反的不算；按正则匹配的说不出是哪几个域名，也不算
func hostsInRule(rule string) []string {
	expr, err := parser.ParseExpr(rule)
	if err != nil {
		return nil
	}
	var hosts []string
	var walk func(ast.Expr)
	walk = func(e ast.Expr) {
		switch v := e.(type) {
		case *ast.ParenExpr:
			walk(v.X)
		case *ast.BinaryExpr:
			walk(v.X)
			walk(v.Y)
		case *ast.CallExpr:
			name, ok := v.Fun.(*ast.Ident)
			if !ok || (!strings.EqualFold(name.Name, "Host") && !strings.EqualFold(name.Name, "HostHeader")) {
				return
			}
			for _, arg := range v.Args {
				literal, ok := arg.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					continue
				}
				host, err := strconv.Unquote(literal.Value)
				if host = strings.ToLower(strings.TrimSpace(host)); err == nil && host != "" && !slices.Contains(hosts, host) {
					hosts = append(hosts, host)
				}
			}
		} // 取反（UnaryExpr）不往里看
	}
	walk(expr)
	return hosts
}
