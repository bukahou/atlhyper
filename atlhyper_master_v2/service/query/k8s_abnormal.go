package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// abnormalCounts 每类不正常的个数（与清单各行的状态同一套规则：都由 convert 判）。
// 不在结果里的类（ConfigMap、Secret、NetworkPolicy、ServiceAccount、LimitRange、Namespace）没有正常与否之分
func abnormalCounts(snap *cluster.ClusterSnapshot) map[string]*int {
	out := map[string]*int{}
	services := withBackends(snap, append([]cluster.Service(nil), snap.Services...))
	count := func(kind string, n int) { out[kind] = &n }
	bad := func(t model.Tone) bool { return t == model.ToneWarn || t == model.ToneCrit }

	n := 0
	for _, d := range convert.DeploymentItems(snap.Deployments) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("deployment", n)
	n = 0
	for _, d := range convert.StatefulSetItems(snap.StatefulSets) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("statefulset", n)
	n = 0
	for _, d := range convert.DaemonSetItems(snap.DaemonSets) {
		if bad(d.Status.Tone) {
			n++
		}
	}
	count("daemonset", n)
	n = 0
	for i := range snap.Jobs {
		if convert.JobResult(&snap.Jobs[i]) == model.JobFailed {
			n++
		}
	}
	count("job", n)
	n = 0
	for _, c := range convert.CronJobItemsWithJobs(snap.CronJobs, snap.Jobs) {
		if c.LastRun != nil && c.LastRun.Result.Code == model.JobFailed {
			n++
		}
	}
	count("cronjob", n)
	n = 0
	for i := range snap.Pods {
		if l := convert.PodStatusLevel(&snap.Pods[i]); l == model.StatusError || l == model.StatusWarning {
			n++
		}
	}
	count("pod", n)
	n = 0
	for i := range services {
		if bad(convert.ServiceStatus(&services[i]).Tone) {
			n++
		}
	}
	count("service", n)
	// Ingress 按对象数：一个 Ingress 有任一行不正常就算一个
	bads := map[string]bool{}
	for _, row := range convert.IngressItems(snap.Ingresses, services) {
		if bad(row.Status.Tone) {
			bads[row.Namespace+"/"+row.Name] = true
		}
	}
	count("ingress", len(bads))
	n = 0
	for i := range snap.PersistentVolumes {
		if bad(convert.PVStatus(snap.PersistentVolumes[i].Phase).Tone) {
			n++
		}
	}
	count("persistentvolume", n)
	n = 0
	for i := range snap.PersistentVolumeClaims {
		if bad(convert.PVCStatus(snap.PersistentVolumeClaims[i].Phase).Tone) {
			n++
		}
	}
	count("persistentvolumeclaim", n)
	n = 0
	for i := range snap.ResourceQuotas {
		if bad(convert.ResourceQuotaItem(&snap.ResourceQuotas[i]).Status.Tone) {
			n++
		}
	}
	count("resourcequota", n)
	n = 0
	for _, e := range convert.EventLogs(snap.Events, "") {
		if e.Severity == model.EventSeverityWarning || e.Severity == model.EventSeverityCritical || e.Severity == model.EventSeverityError {
			n++
		}
	}
	count("event", n)
	return out
}
