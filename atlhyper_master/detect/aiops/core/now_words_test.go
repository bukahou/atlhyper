package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 从外面打不开的入口：背后谁一个就绪的都没有。路由直接指着的先看，再顺着调用往下；还有副本能用的、人缩到 0 的不算
func TestDownBehind(t *testing.T) {
	const entry = "shop/ingress/web"
	graph := &aiops.DependencyGraph{Edges: []*aiops.GraphEdge{
		{From: entry, To: "shop/service/web@prod", Type: "routes_to"},
		{From: "shop/ingress/other", To: "shop/service/pay@prod", Type: "routes_to"},
		{From: "shop/service/web@prod", To: "shop/service/cart@prod", Type: "calls"},
		{From: "shop/service/cart@prod", To: "shop/service/web@prod", Type: "calls"},
	}}
	replicas := func(name string, desired, available int32) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: name, Replicas: desired, Available: available}}
	}
	for _, c := range []struct {
		name        string
		deployments []cluster.Deployment
		want        string
	}{
		{"入口指着的那个全断了", []cluster.Deployment{replicas("web", 2, 0), replicas("cart", 1, 0)}, "shop/deployment/web"},
		{"它自己好好的，它调用的全断了", []cluster.Deployment{replicas("web", 2, 2), replicas("cart", 1, 0)}, "shop/deployment/cart"},
		{"还剩一个能用", []cluster.Deployment{replicas("web", 2, 1), replicas("cart", 1, 1)}, ""},
		{"人缩到 0 的", []cluster.Deployment{replicas("web", 0, 0), replicas("cart", 1, 1)}, ""},
		{"坏的是别的入口后面的", []cluster.Deployment{replicas("web", 1, 1), replicas("cart", 1, 1), replicas("pay", 1, 0)}, ""},
	} {
		snap := &cluster.ClusterSnapshot{Deployments: c.deployments}
		behind := &behindServices{}
		pods, subjects := map[string][]string{}, map[string]string{}
		for _, d := range c.deployments {
			pod := "shop/pod/" + d.Summary.Name + "-1"
			pods["shop/service/"+d.Summary.Name+"@prod"], subjects[pod] = []string{pod}, "shop/deployment/"+d.Summary.Name
		}
		behind.observe("east", snap, pods, subjects, time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC))
		got := ""
		if b := behind.downBehind("east", graph, snap, entry); b != nil {
			got = b.Subject
		}
		if got != c.want {
			t.Errorf("%s：说成 %q，应是 %q", c.name, got, c.want)
		}
	}
}
