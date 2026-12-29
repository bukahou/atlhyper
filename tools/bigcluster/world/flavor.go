package world

import (
	"maps"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// Flavor 集群是哪一种环境：K8s 的发行版、入口、网络插件、有没有 metrics-server、卷是什么做的。零值 = 量规模用的那一种
type Flavor struct {
	Name    string
	Kubelet string // kubelet 报的版本
	// NodeAnnotations 网络插件与发行版写在节点上的注解
	NodeAnnotations map[string]string
	// IngressClass 装着的 IngressClass 与它的控制器；没有为空串
	IngressClass, IngressController string
	IngressDefault                  bool
	// Routes 有没有对外的域名（用上面那个 IngressClass）
	Routes bool
	// Gateway 用的是 Cilium 的 Gateway API
	Gateway       bool
	APIGroups     []string // 内建的之外，API server 上还有哪几组
	MetricsServer bool
	HostPath      bool // 卷是机器上的目录
}

var flavors = map[string]Flavor{
	"k3s-nginx": {Kubelet: "v1.33.1+k3s1", NodeAnnotations: flannel, IngressClass: "nginx", IngressController: "k8s.io/ingress-nginx", Routes: true,
		APIGroups: []string{"helm.cattle.io", "k3s.cattle.io"}, MetricsServer: true, HostPath: true},
	"k3s-traefik": {Kubelet: "v1.33.1+k3s1", NodeAnnotations: flannel, IngressClass: "traefik", IngressController: "traefik.io/ingress-controller", IngressDefault: true, Routes: true,
		APIGroups: []string{"helm.cattle.io", "k3s.cattle.io", "traefik.io"}, MetricsServer: true, HostPath: true},
	"cilium": {Kubelet: "v1.32.4", Gateway: true, APIGroups: []string{"cilium.io", "gateway.networking.k8s.io"}, MetricsServer: true},
	"none":   {Kubelet: "v1.31.0"},
}

var flannel = map[string]string{"flannel.alpha.coreos.com/backend-type": "vxlan", "k3s.io/hostname": "node"}

// FlavorNames 有哪几种
func FlavorNames() []string { return slices.Sorted(maps.Keys(flavors)) }

// FlavorOf 按名字取；没有这一种时 ok 为假
func FlavorOf(name string) (f Flavor, ok bool) {
	f, ok = flavors[name]
	f.Name = name
	return f, ok
}

// builtinGroups 每个 K8s 都有的几组接口
var builtinGroups = []string{"apps", "autoscaling", "batch", "discovery.k8s.io", "networking.k8s.io", "policy", "rbac.authorization.k8s.io", "storage.k8s.io"}

// Documents 不走类型化编码的几个地址：版本、有哪几组接口、入口类、Gateway 与它的路由
func (w *World) Documents() map[string]any {
	f := w.Flavor
	if f.Name == "" {
		return nil
	}
	type doc = map[string]any
	list := func(kind string, items ...any) doc {
		return doc{"apiVersion": "v1", "kind": kind, "metadata": doc{"resourceVersion": "1000000"}, "items": append([]any{}, items...)}
	}
	groups := slices.Concat(builtinGroups, f.APIGroups)
	if f.MetricsServer {
		groups = append(groups, "metrics.k8s.io")
	}
	var served []any
	for _, g := range groups {
		served = append(served, doc{"name": g, "versions": []any{doc{"groupVersion": g + "/v1", "version": "v1"}}, "preferredVersion": doc{"groupVersion": g + "/v1", "version": "v1"}})
	}
	out := map[string]any{
		"/version": doc{"gitVersion": f.Kubelet, "major": "1", "minor": f.Kubelet[3:5]},
		"/api":     doc{"kind": "APIVersions", "versions": []any{"v1"}},
		"/apis":    doc{"kind": "APIGroupList", "apiVersion": "v1", "groups": served},
	}
	classes := list("IngressClassList")
	if f.IngressClass != "" {
		meta := doc{"name": f.IngressClass}
		if f.IngressDefault {
			meta["annotations"] = doc{"ingressclass.kubernetes.io/is-default-class": "true"}
		}
		classes = list("IngressClassList", doc{"apiVersion": "networking.k8s.io/v1", "kind": "IngressClass", "metadata": meta, "spec": doc{"controller": f.IngressController}})
	}
	out["/apis/networking.k8s.io/v1/ingressclasses"] = classes
	if f.Gateway {
		const gateway = "gateway.networking.k8s.io/v1"
		app := w.ServiceNames(1)[0]
		out["/apis/gateway.networking.k8s.io/v1/gatewayclasses"] = list("GatewayClassList", doc{"apiVersion": gateway, "kind": "GatewayClass", "metadata": doc{"name": "cilium"}, "spec": doc{"controllerName": "io.cilium/gateway-controller"}})
		out["/apis/gateway.networking.k8s.io/v1/gateways"] = list("GatewayList", doc{"apiVersion": gateway, "kind": "Gateway", "metadata": doc{"name": "main", "namespace": app.Namespace}, "spec": doc{"gatewayClassName": "cilium", "listeners": []any{}}})
		out["/apis/gateway.networking.k8s.io/v1/httproutes"] = list("HTTPRouteList", doc{"apiVersion": gateway, "kind": "HTTPRoute", "metadata": doc{"name": app.Name, "namespace": app.Namespace},
			"spec": doc{"hostnames": []any{app.Name + ".invalid"}, "parentRefs": []any{doc{"name": "main"}}, "rules": []any{doc{"backendRefs": []any{doc{"name": app.Name, "port": 80}}}}}})
	}
	return out
}

// OwnNamespace Station 在哪个命名空间
const OwnNamespace = "atlhyper"

// OwnObjects 用安装包装好的 Station 与它的采集器入口：体检按它们给出能直接跑的命令
func (w *World) OwnObjects() (*appsv1.StatefulSet, *corev1.Service) {
	labels := map[string]string{"app.kubernetes.io/name": "atlhyper", "app.kubernetes.io/instance": "atlhyper", "app.kubernetes.io/component": "station", "app.kubernetes.io/managed-by": "Helm", "helm.sh/chart": "atlhyper-4.0.0"}
	pod := corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "station", Image: "registry.example.com/atlhyper-station:4.0.0"}}}}
	set := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "atlhyper-station", Namespace: OwnNamespace, Labels: labels, UID: "own-station", CreationTimestamp: metav1.NewTime(w.born)},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr(int32(1)), Selector: &metav1.LabelSelector{MatchLabels: labels}, Template: pod}, Status: appsv1.StatefulSetStatus{Replicas: 1, ReadyReplicas: 1}}
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "atlhyper-otel-collector", Namespace: OwnNamespace, UID: "own-collector", CreationTimestamp: metav1.NewTime(w.born)},
		Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, Ports: []corev1.ServicePort{{Name: "otlp-grpc", Port: 4317, TargetPort: intstr.FromInt32(4317), Protocol: corev1.ProtocolTCP}}}}
	return set, svc
}
