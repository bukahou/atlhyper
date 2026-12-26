package k8s

import (
	"context"
	"fmt"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var gatewayGVR = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}

var gatewayLog = logger.Module("GatewayRepo")

// gatewayWarnEvery 没有读 Gateway 的权限时多久提醒一次（每轮快照都报会刷屏）
const gatewayWarnEvery = time.Hour

// gatewayLister 列 Gateway；没有读权限时不算出错，隔一阵提醒一次
type gatewayLister struct {
	mu       sync.Mutex
	lastWarn time.Time
}

// list 列出全集群 Gateway；集群没装 Gateway API 时为空（采到了）；没有读权限时 collected = false
func (g *gatewayLister) list(ctx context.Context, cfg *rest.Config) ([]cluster.Gateway, bool, error) {
	if cfg == nil {
		return []cluster.Gateway{}, true, nil
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, false, fmt.Errorf("create dynamic client: %w", err)
	}
	list, err := dyn.Resource(gatewayGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
			return []cluster.Gateway{}, true, nil
		}
		if apierrors.IsForbidden(err) {
			g.mu.Lock()
			if now := time.Now(); now.Sub(g.lastWarn) >= gatewayWarnEvery {
				g.lastWarn = now
				gatewayLog.Info("没有读 Gateway 的权限，资源页的 Gateway 一类标为没采到（要列出时给 Station 加 gateway.networking.k8s.io gateways 的 get / list）")
			}
			g.mu.Unlock()
			return []cluster.Gateway{}, false, nil
		}
		return nil, false, fmt.Errorf("list gateways: %w", err)
	}
	out := make([]cluster.Gateway, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, gatewayObject(&list.Items[i]))
	}
	return out, true, nil
}

// gatewayObject 一个 Gateway 的形状级字段：监听（端口、协议、允许的域名、证书的名字）、挂了几条路由、状态是否正常。
// 证书只取引用的名字（certificateRefs），不读 Secret
func gatewayObject(u *unstructured.Unstructured) cluster.Gateway {
	ns := u.GetNamespace()
	out := cluster.Gateway{Namespace: ns, Name: u.GetName(), CreatedAt: u.GetCreationTimestamp().UTC(), Listeners: []cluster.GatewayListener{}}
	out.ClassName, _, _ = unstructured.NestedString(u.Object, "spec", "gatewayClassName")
	attached := map[string]int32{}
	statusListeners, _, _ := unstructured.NestedSlice(u.Object, "status", "listeners")
	for _, sl := range statusListeners {
		if m, ok := sl.(map[string]any); ok {
			name, _, _ := unstructured.NestedString(m, "name")
			n, _, _ := unstructured.NestedInt64(m, "attachedRoutes")
			attached[name] = int32(n)
			out.AttachedRoutes += int32(n)
		}
	}
	listeners, _, _ := unstructured.NestedSlice(u.Object, "spec", "listeners")
	for _, l := range listeners {
		m, ok := l.(map[string]any)
		if !ok {
			continue
		}
		gl := cluster.GatewayListener{Certificates: []string{}}
		gl.Name, _, _ = unstructured.NestedString(m, "name")
		gl.Protocol, _, _ = unstructured.NestedString(m, "protocol")
		gl.Hostname, _, _ = unstructured.NestedString(m, "hostname")
		if port, found, _ := unstructured.NestedInt64(m, "port"); found {
			gl.Port = int32(port)
		}
		refs, _, _ := unstructured.NestedSlice(m, "tls", "certificateRefs")
		for _, r := range refs {
			if ref, ok := r.(map[string]any); ok {
				if name, _, _ := unstructured.NestedString(ref, "name"); name != "" {
					gl.Certificates = append(gl.Certificates, refNamespace(ref, ns)+"/"+name)
				}
			}
		}
		gl.AttachedRoutes = attached[gl.Name]
		out.Listeners = append(out.Listeners, gl)
	}
	out.Ready = gatewayReady(u)
	return out
}

// gatewayReady status.conditions 里 Accepted 与 Programmed 都是 True；两个都没有时为 nil（还没有状态）
func gatewayReady(u *unstructured.Unstructured) *bool {
	conds, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	seen, all := false, true
	for _, c := range conds {
		cond, ok := c.(map[string]any)
		if !ok || (cond["type"] != "Accepted" && cond["type"] != "Programmed") {
			continue
		}
		seen = true
		all = all && cond["status"] == "True"
	}
	if !seen {
		return nil
	}
	return &all
}
