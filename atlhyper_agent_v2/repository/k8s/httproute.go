package k8s

import (
	"context"
	"fmt"
	"sort"

	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"AtlHyper/model_v3/cluster"
)

// FetchHTTPRouteObjects 列出全集群 HTTPRoute，整理成资源页要的形状；集群没装 Gateway API 时为空、不算出错
func FetchHTTPRouteObjects(ctx context.Context, cfg *rest.Config) ([]cluster.HTTPRoute, error) {
	if cfg == nil {
		return []cluster.HTTPRoute{}, nil
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create dynamic client: %w", err)
	}
	list, err := dyn.Resource(httpRouteGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if err != nil {
		if errors.IsNotFound(err) || meta.IsNoMatchError(err) {
			return []cluster.HTTPRoute{}, nil
		}
		return nil, fmt.Errorf("list httproutes: %w", err)
	}
	out := make([]cluster.HTTPRoute, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, httpRouteObject(&list.Items[i]))
	}
	return out, nil
}

// httpRouteObject 一条 HTTPRoute 的形状级字段：域名、挂在哪些 Gateway、转给哪些 Service、几条规则、是否被接受。
// parentRefs / backendRefs 没写命名空间的按 HTTPRoute 自己的补（Gateway API 的规范行为）
func httpRouteObject(u *unstructured.Unstructured) cluster.HTTPRoute {
	ns := u.GetNamespace()
	out := cluster.HTTPRoute{Namespace: ns, Name: u.GetName(), CreatedAt: u.GetCreationTimestamp().UTC(), Hostnames: []string{}, Parents: []string{}, Backends: []string{}}
	if hosts, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "hostnames"); hosts != nil {
		out.Hostnames = hosts
	}
	parents, _, _ := unstructured.NestedSlice(u.Object, "spec", "parentRefs")
	for _, p := range parents {
		if ref, ok := p.(map[string]any); ok {
			if name, _, _ := unstructured.NestedString(ref, "name"); name != "" {
				out.Parents = append(out.Parents, refNamespace(ref, ns)+"/"+name)
			}
		}
	}
	rules, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	out.Rules = len(rules)
	seen := map[string]bool{}
	for _, r := range rules {
		rule, ok := r.(map[string]any)
		if !ok {
			continue
		}
		refs, _, _ := unstructured.NestedSlice(rule, "backendRefs")
		for _, b := range refs {
			ref, ok := b.(map[string]any)
			if !ok {
				continue
			}
			name, _, _ := unstructured.NestedString(ref, "name")
			if name == "" {
				continue
			}
			key := refNamespace(ref, ns) + "/" + name
			if port, found, _ := unstructured.NestedInt64(ref, "port"); found {
				key = fmt.Sprintf("%s:%d", key, port)
			}
			if !seen[key] {
				seen[key] = true
				out.Backends = append(out.Backends, key)
			}
		}
	}
	sort.Strings(out.Backends)
	out.Accepted = routeAccepted(u)
	return out
}

func refNamespace(ref map[string]any, def string) string {
	if ns, _, _ := unstructured.NestedString(ref, "namespace"); ns != "" {
		return ns
	}
	return def
}

// routeAccepted status.parents 里每个 Gateway 的 Accepted 条件都是 True；还没有状态（或没有 Accepted 条件）为 nil
func routeAccepted(u *unstructured.Unstructured) *bool {
	parents, _, _ := unstructured.NestedSlice(u.Object, "status", "parents")
	seen, all := false, true
	for _, p := range parents {
		parent, ok := p.(map[string]any)
		if !ok {
			continue
		}
		conds, _, _ := unstructured.NestedSlice(parent, "conditions")
		for _, c := range conds {
			cond, ok := c.(map[string]any)
			if !ok || cond["type"] != "Accepted" {
				continue
			}
			seen = true
			all = all && cond["status"] == "True"
		}
	}
	if !seen {
		return nil
	}
	return &all
}
