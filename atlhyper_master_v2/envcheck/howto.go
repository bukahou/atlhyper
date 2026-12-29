package envcheck

import (
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

func link(to string) *model.EnvironmentHow {
	return &model.EnvironmentHow{Kind: model.EnvironmentHowLink, Link: to, Hosts: []string{}}
}

// setting 打开安装包里的一项：是用 Helm 直接装的给一条能跑的命令；由 Argo CD 之类照清单装的，在集群里改会被改回去，给那一项怎么写
func (c *check) setting(key, value string) *model.EnvironmentHow {
	release, direct := c.helmRelease()
	if !direct {
		return &model.EnvironmentHow{Kind: model.EnvironmentHowSetting, Code: key + "=" + value, Hosts: []string{}}
	}
	return &model.EnvironmentHow{Kind: model.EnvironmentHowCommand, Hosts: []string{},
		Code: fmt.Sprintf("helm upgrade %s ./deploy/helm/atlhyper --namespace %s --reset-then-reuse-values --set %s=%s", release, c.Snapshot.AgentNamespace, key, value)}
}

// helmRelease Station 是哪一次 Helm 安装装的；direct 为假 = 不是用 Helm 直接装的（没有它的标签，或归 Argo CD 管）
func (c *check) helmRelease() (release string, direct bool) {
	for i := range c.Snapshot.StatefulSets {
		s := &c.Snapshot.StatefulSets[i]
		if s.Summary.Namespace != c.Snapshot.AgentNamespace || s.Labels["app.kubernetes.io/component"] != "station" ||
			s.Labels["app.kubernetes.io/managed-by"] != "Helm" || s.Labels["helm.sh/chart"] == "" {
			continue
		}
		app, _ := c.Snapshot.ArgoOwner(s.Annotations, s.Labels)
		return s.Labels[cluster.ArgoInstanceLabel], app == nil && s.Labels[cluster.ArgoInstanceLabel] != ""
	}
	return "", false
}

// appNamespaces 命令里先填上的命名空间：对外域名后面的那几个（多半就是应用）；没有对外的，是跑着东西、又不是 K8s 和我们自己的
func (c *check) appNamespaces() []string {
	usable := func(ns string) bool {
		return ns != "" && ns != c.Snapshot.AgentNamespace && !strings.HasPrefix(ns, "kube-")
	}
	var out []string
	add := func(ns string) {
		if usable(ns) && !slices.Contains(out, ns) {
			out = append(out, ns)
		}
	}
	for _, r := range c.Snapshot.Routes {
		for _, b := range r.Backends {
			ns, _, _ := strings.Cut(b, "/")
			add(ns)
		}
	}
	if len(out) == 0 {
		for i := range c.Snapshot.Deployments {
			add(c.Snapshot.Deployments[i].Summary.Namespace)
		}
	}
	slices.Sort(out)
	return firstFew(out)
}

// otlpEndpoint 应用把数据发到哪里：我们自己命名空间里开着 4317 的那个 Service
func (c *check) otlpEndpoint() string {
	const port = 4317
	for i := range c.Snapshot.Services {
		s := &c.Snapshot.Services[i]
		if s.Summary.Namespace == c.Snapshot.AgentNamespace && slices.ContainsFunc(s.Ports, func(p cluster.ServicePort) bool { return p.Port == port }) {
			return fmt.Sprintf("OTEL_EXPORTER_OTLP_ENDPOINT=http://%s.%s.svc:%d", s.Summary.Name, s.Summary.Namespace, port)
		}
	}
	return ""
}
