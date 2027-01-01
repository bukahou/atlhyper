package convert

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 「谁在用」：哪些工作负载的 Pod 模板引用着一个 ConfigMap / Secret

// workloadTemplate 一个工作负载与它的 Pod 模板（找「谁在用」）
type workloadTemplate struct {
	ref      model.DetailRef
	template *cluster.PodTemplate
}

// templateKinds workloadTemplates 读的那几类（「谁在用」这一节这一轮采没采到看它们）
var templateKinds = []string{cluster.StaleKindDeployments, cluster.StaleKindStatefulSets, cluster.StaleKindDaemonSets, cluster.StaleKindCronJobs}

func workloadTemplates(snap *cluster.ClusterSnapshot, namespace string) []workloadTemplate {
	var out []workloadTemplate
	add := func(kind, ns, name string, t *cluster.PodTemplate) {
		if ns == namespace {
			out = append(out, workloadTemplate{ref: model.DetailRef{Kind: kind, Namespace: ns, Name: name}, template: t})
		}
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		add("deployment", d.Summary.Namespace, d.Summary.Name, &d.Template)
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		add("statefulset", s.Summary.Namespace, s.Summary.Name, &s.Template)
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		add("daemonset", d.Summary.Namespace, d.Summary.Name, &d.Template)
	}
	for i := range snap.CronJobs {
		c := &snap.CronJobs[i]
		add("cronjob", c.Namespace, c.Name, &c.Template)
	}
	return out
}

// templateUses 模板有没有引用这个 ConfigMap / Secret（环境变量的单项引用、整份引入或挂载）
func templateUses(t *cluster.PodTemplate, volumeType, envPrefix, name string) bool {
	for _, v := range t.Volumes {
		if v.Type == volumeType && v.Source == name || volumeType == cluster.VolumeTypeSecret && slices.Contains(v.Secrets, name) {
			return true
		}
	}
	for _, c := range t.LongRunning() {
		for _, e := range c.Envs {
			if e.ValueFrom == envPrefix+name || strings.HasPrefix(e.ValueFrom, envPrefix+name+"/") {
				return true
			}
		}
		for _, src := range c.EnvFrom {
			if src.Kind+":" == envPrefix && src.Name == name {
				return true
			}
		}
	}
	return false
}
