package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// AbnormalCounts 每类不正常的个数（与清单各行的状态同一套规则）。资源个数与命名空间抽屉共用。
// 不在结果里的类（ConfigMap、Secret、NetworkPolicy、ServiceAccount、LimitRange、Namespace）没有正常与否之分
func AbnormalCounts(snap *cluster.ClusterSnapshot) map[string]*int {
	out := map[string]*int{}
	services := append([]cluster.Service(nil), snap.Services...)
	for i := range services {
		services[i].Backends = serviceresolve.Of(snap).SelectedBackends(&services[i])
	}
	count := func(kind string, n int) { out[kind] = &n }
	bad := func(t model.Tone) bool { return t == model.ToneWarn || t == model.ToneCrit }

	n := 0
	for _, d := range DeploymentItems(snap.Deployments) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("deployment", n)
	n = 0
	for _, d := range StatefulSetItems(snap.StatefulSets) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("statefulset", n)
	n = 0
	for _, d := range DaemonSetItems(snap.DaemonSets) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("daemonset", n)
	n = 0
	for i := range snap.Jobs {
		if JobResult(&snap.Jobs[i]) == model.JobFailed {
			n++
		}
	}
	count("job", n)
	n = 0
	for _, c := range CronJobItemsWithJobs(snap.CronJobs, snap.Jobs) {
		if c.LastRun != nil && c.LastRun.Result.Code == model.JobFailed {
			n++
		}
	}
	count("cronjob", n)
	n = 0
	replaced := cluster.FindReplacedPods(snap)
	for i := range snap.Pods {
		if l := PodShownLevel(&snap.Pods[i], replaced); l == model.StatusError || l == model.StatusWarning {
			n++
		}
	}
	count("pod", n)
	n = 0
	for _, g := range GatewayItems(snap.Gateways) {
		if g.Tone == string(model.ToneWarn) {
			n++
		}
	}
	count("gateway", n)
	n = 0
	for i := range services {
		if bad(ServiceStatus(&services[i]).Tone) {
			n++
		}
	}
	count("service", n)
	// Ingress 按对象数：一个 Ingress 有任一行不正常就算一个
	bads := map[string]bool{}
	for _, row := range IngressItems(snap.Ingresses, services) {
		if bad(row.Status.Tone) {
			bads[row.Namespace+"/"+row.Name] = true
		}
	}
	count("ingress", len(bads))
	n = 0
	for i := range snap.PersistentVolumes {
		if bad(PVStatus(snap.PersistentVolumes[i].Phase).Tone) {
			n++
		}
	}
	count("persistentvolume", n)
	n = 0
	for i := range snap.PersistentVolumeClaims {
		if bad(PVCStatus(snap.PersistentVolumeClaims[i].Phase).Tone) {
			n++
		}
	}
	count("persistentvolumeclaim", n)
	n = 0
	for i := range snap.ResourceQuotas {
		if bad(ResourceQuotaItem(&snap.ResourceQuotas[i]).Status.Tone) {
			n++
		}
	}
	count("resourcequota", n)
	n = 0
	for _, e := range EventLogs(snap.Events, "") {
		if e.Severity == model.EventSeverityWarning || e.Severity == model.EventSeverityCritical || e.Severity == model.EventSeverityError {
			n++
		}
	}
	count("event", n)
	return out
}
