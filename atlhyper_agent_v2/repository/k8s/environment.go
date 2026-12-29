package k8s

import (
	"context"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var (
	ingressClassGVR = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingressclasses"}
	gatewayClassGVR = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gatewayclasses"}
	nodeGVR         = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "nodes"}
)

const defaultIngressClass = "ingressclass.kubernetes.io/is-default-class"

var environmentLog = logger.Module("Environment")

type environmentRepository struct{ config *rest.Config }

// NewEnvironmentRepository 看这个集群是什么样
func NewEnvironmentRepository(client sdk.K8sClient) repository.EnvironmentRepository {
	return &environmentRepository{config: client.RestConfig()}
}

// ReadEnvironment 见接口：一样读不到只少那一样，记在 Unread 里
func (r *environmentRepository) ReadEnvironment(ctx context.Context) cluster.Environment {
	var out cluster.Environment
	if r.config == nil {
		out.Unread = []string{cluster.EnvironmentVersion, cluster.EnvironmentIngressClasses, cluster.EnvironmentGatewayClasses, cluster.EnvironmentAPIGroups, cluster.EnvironmentNodes}
		return out
	}
	unread := func(what string, err error) {
		out.Unread = append(out.Unread, what)
		environmentLog.Debug("认环境时有一样没读到", "what", what, "err", err)
	}
	disco, err := discovery.NewDiscoveryClientForConfig(r.config)
	if err != nil {
		unread(cluster.EnvironmentVersion, err)
		unread(cluster.EnvironmentAPIGroups, err)
	} else {
		if v, err := disco.ServerVersion(); err != nil {
			unread(cluster.EnvironmentVersion, err)
		} else {
			out.Version = v.GitVersion
		}
		if groups, err := disco.ServerGroups(); err != nil {
			unread(cluster.EnvironmentAPIGroups, err)
		} else {
			for _, g := range groups.Groups {
				if g.Name != "" {
					out.APIGroups = append(out.APIGroups, g.Name)
				}
			}
			slices.Sort(out.APIGroups)
		}
	}
	dyn, err := dynamic.NewForConfig(r.config)
	if err != nil {
		for _, what := range []string{cluster.EnvironmentIngressClasses, cluster.EnvironmentGatewayClasses, cluster.EnvironmentNodes} {
			unread(what, err)
		}
		return out
	}
	if out.IngressClasses, err = classes(ctx, dyn, ingressClassGVR, "controller"); err != nil {
		unread(cluster.EnvironmentIngressClasses, err)
	}
	if out.GatewayClasses, err = classes(ctx, dyn, gatewayClassGVR, "controllerName"); err != nil {
		unread(cluster.EnvironmentGatewayClasses, err)
	}
	nodes, err := dyn.Resource(nodeGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		unread(cluster.EnvironmentNodes, err)
		return out
	}
	out.NodeAnnotations = annotationOwners(nodes.Items)
	return out
}

// classes 一种入口类的名字与控制器；没装那一组接口的为空，不算没读到
func classes(ctx context.Context, dyn dynamic.Interface, gvr schema.GroupVersionResource, controllerField string) ([]cluster.EnvironmentClass, error) {
	list, err := dyn.Resource(gvr).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]cluster.EnvironmentClass, 0, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		controller, _, _ := unstructured.NestedString(item.Object, "spec", controllerField)
		out = append(out, cluster.EnvironmentClass{Name: item.GetName(), Controller: controller, Default: item.GetAnnotations()[defaultIngressClass] == "true"})
	}
	return out, nil
}

// annotationOwners 节点注解的键里斜杠前面的部分，去重排序
func annotationOwners(nodes []unstructured.Unstructured) []string {
	seen := map[string]bool{}
	for i := range nodes {
		for key := range nodes[i].GetAnnotations() {
			if owner, _, ok := strings.Cut(key, "/"); ok {
				seen[owner] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for owner := range seen {
		out = append(out, owner)
	}
	slices.Sort(out)
	return out
}
