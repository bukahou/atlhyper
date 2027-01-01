package envcheck

import (
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// collected 采得到的入口：页面上叫什么，它的 Pod 带什么标签（与采集器找它的是同一个），指标端口叫什么
var collected = map[string]struct {
	name, label string
	values      []string
	port        string
}{
	cluster.IngressNginx:   {"ingress-nginx", labelAppName, []string{"ingress-nginx", rke2Nginx}, "metrics"},
	cluster.IngressTraefik: {"Traefik", labelAppName, []string{"traefik"}, "metrics"},
	cluster.IngressCilium:  {networkCilium, "k8s-app", []string{"cilium-envoy", "cilium"}, "envoy-metrics"},
}

const (
	labelAppName = "app.kubernetes.io/name"
	rke2Nginx    = "rke2-ingress-nginx"
	labelChart   = "helm.sh/chart"
)

func productNames(kinds []string) []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, collected[k].name)
	}
	return out
}

func ingressPods(snap *cluster.ClusterSnapshot, kind string) []*cluster.Pod {
	want := collected[kind]
	var out []*cluster.Pod
	for i := range snap.Pods {
		if p := &snap.Pods[i]; !p.IsFinished() && slices.Contains(want.values, p.Labels[want.label]) {
			out = append(out, p)
		}
	}
	return out
}

// exposesMetrics 容器声明了指标端口。Cilium 单独跑的 Envoy 有的版本不声明，采集器按默认的端口去抓
func exposesMetrics(p *cluster.Pod, kind string) bool {
	if kind == cluster.IngressCilium && p.Labels["k8s-app"] == "cilium-envoy" {
		return true
	}
	return slices.ContainsFunc(p.Containers, func(c cluster.PodContainerDetail) bool {
		return slices.ContainsFunc(c.Ports, func(port cluster.ContainerPort) bool { return port.Name == collected[kind].port })
	})
}

// turnOnMetrics 怎么把它自己的指标打开。用 Helm 直接装的 ingress-nginx 给一条能跑的命令（钉住现在的版本，不顺带升级）；
// 归 Argo CD 之类管的、RKE2 自带的给那一项怎么写；直接应用清单装的给参数怎么加
func (c *check) turnOnMetrics(kind string) *model.EnvironmentHow {
	how := func(kind, code string) *model.EnvironmentHow {
		return &model.EnvironmentHow{Kind: kind, Code: code, Link: model.EnvironmentLinkIngress, Hosts: []string{}}
	}
	switch kind {
	case cluster.IngressTraefik:
		return how(model.EnvironmentHowSetting, "metrics.prometheus.entryPoint=metrics")
	case cluster.IngressCilium:
		return how(model.EnvironmentHowSetting, "envoy.prometheus.enabled=true")
	}
	const setting = "controller.metrics.enabled=true"
	namespace, labels, annotations := c.nginxWorkload()
	chart, version := cutVersion(labels[labelChart])
	app, _ := c.Snapshot.ArgoOwner(annotations, labels)
	switch {
	case labels == nil, chart == "" && app == nil:
		return how(model.EnvironmentHowArgument, "--enable-metrics=true")
	case app != nil, chart != "ingress-nginx", labels["app.kubernetes.io/managed-by"] != "Helm", labels[cluster.ArgoInstanceLabel] == "":
		return how(model.EnvironmentHowSetting, setting)
	}
	return how(model.EnvironmentHowCommand, fmt.Sprintf("helm upgrade %s ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version %s --namespace %s --reuse-values --set %s",
		labels[cluster.ArgoInstanceLabel], version, namespace, setting))
}

// nginxWorkload 跑着 ingress-nginx 的 Deployment 或 DaemonSet；没有认出来时标签为 nil
func (c *check) nginxWorkload() (namespace string, labels, annotations map[string]string) {
	is := func(l map[string]string) bool {
		return slices.Contains(collected[cluster.IngressNginx].values, l[labelAppName]) && l["app.kubernetes.io/component"] == "controller"
	}
	for i := range c.Snapshot.Deployments {
		if d := &c.Snapshot.Deployments[i]; is(d.Labels) {
			return d.Summary.Namespace, d.Labels, d.Annotations
		}
	}
	for i := range c.Snapshot.DaemonSets {
		if d := &c.Snapshot.DaemonSets[i]; is(d.Labels) {
			return d.Summary.Namespace, d.Labels, d.Annotations
		}
	}
	return "", nil, nil
}

// cutVersion 安装包的标签「名字-版本」拆成两段：名字里可以有横线，版本从最后一个跟着数字的横线开始
func cutVersion(label string) (chart, version string) {
	for i := len(label) - 1; i > 0; i-- {
		if label[i-1] == '-' && label[i] >= '0' && label[i] <= '9' && strings.Count(label[i:], ".") >= 2 {
			return label[:i-1], label[i:]
		}
	}
	return label, ""
}
