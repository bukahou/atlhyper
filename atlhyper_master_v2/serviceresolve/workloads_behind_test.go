package serviceresolve

import (
	"slices"
	"testing"

	"AtlHyper/model_v3/cluster"
)

// Service 后面的工作负载：一个 Pod 都没有时按 Deployment 的模板标签认；StatefulSet 靠选中的 Pod 认；
// 缩到 0 的、别的命名空间的、标签不对的不算；没有这个 Service 或没有选择器时为空
func TestWorkloadsBehind(t *testing.T) {
	zero := int32(0)
	web, sts := map[string]string{"app": "web"}, map[string]string{"app": "db"}
	dep := func(ns, name string, labels map[string]string, replicas *int32) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: name}, Spec: cluster.DeploymentSpec{Replicas: replicas}, Template: cluster.PodTemplate{Labels: labels}}
	}
	svc := func(name string, selector map[string]string) cluster.Service {
		return cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: name}, Selector: selector}
	}
	r := Resolver{ClusterSnapshot: &cluster.ClusterSnapshot{
		Services:    []cluster.Service{svc("web", web), svc("db", sts), svc("external", nil)},
		Deployments: []cluster.Deployment{dep("shop", "web", web, nil), dep("shop", "web-old", web, &zero), dep("other", "web", web, nil), dep("shop", "api", map[string]string{"app": "api"}, nil)},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}, Labels: sts}},
	}}
	for name, want := range map[string][]WorkloadRef{
		"web": {{"Deployment", "shop", "web"}}, "db": {{"StatefulSet", "shop", "db"}}, "external": nil, "missing": nil,
	} {
		if got := r.WorkloadsBehind("shop", name); !slices.Equal(got, want) {
			t.Errorf("%s：%+v，要 %+v", name, got, want)
		}
	}
}
