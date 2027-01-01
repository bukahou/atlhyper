package scenarios

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
	logmodel "AtlHyper/model/log"
	"AtlHyper/model/metrics"
	slomodel "AtlHyper/model/slo"
)

func (c *sceneCron) addTo(snap *cluster.ClusterSnapshot, now time.Time) {
	cron := cluster.CronJob{CommonMeta: kube.CommonMeta{Namespace: c.ns, Name: c.name}, Schedule: c.schedule}
	for i, r := range c.runs[max(len(c.runs)-3, 0):] {
		if now.Before(r.start) {
			continue
		}
		job := cluster.Job{CommonMeta: kube.CommonMeta{Namespace: c.ns, Name: c.name + "-" + r.start.Format("20060102"), OwnerKind: "CronJob", OwnerName: c.name}, StartTime: &c.runs[max(len(c.runs)-3, 0)+i].start}
		cron.LastScheduleTime = job.StartTime
		switch stamp := r.finish.UTC().Format(time.RFC3339); {
		case r.finish.IsZero() || now.Before(r.finish):
			job.Active, cron.ActiveJobs = 1, 1
		case r.failed:
			job.Failed = 1
			job.Conditions = []cluster.WorkloadCondition{{Type: "Failed", Status: "True", Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit", LastTransitionTime: stamp}}
		default:
			finish := r.finish
			job.Succeeded, job.Complete, job.FinishTime, cron.LastSuccessfulTime = 1, true, &finish, &finish
			job.Conditions = []cluster.WorkloadCondition{{Type: "Complete", Status: "True", LastTransitionTime: stamp}}
		}
		snap.Jobs = append(snap.Jobs, job)
	}
	snap.CronJobs = append(snap.CronJobs, cron)
}

// query Agent 查一次遥测的存储
func (w *sceneWorld) query(now time.Time) *cluster.OTelSnapshot {
	newest := w.newest
	out := &cluster.OTelSnapshot{Freshness: &newest, APMServices: []apm.APMService{}, APMTopology: &apm.Topology{CallerSide: true, CallerK8s: true},
		LogsSummary: &logmodel.Summary{SeverityCounts: map[string]int64{}, ServiceErrors: []logmodel.ServiceErrorCount{}}}
	if !w.collectorStopped { // 入口的指标在来：没有请求时是空的一份
		out.SLOIngress = []slomodel.IngressSLO{}
	}
	id := func(a *sceneApp) string { return a.ns + "/" + a.name + "@prod" }
	for _, a := range w.apps {
		recent := a.window.recent(recentSlots)
		if recent.logErrors > 0 {
			out.LogsSummary.SeverityCounts["ERROR"] += recent.logErrors
			out.LogsSummary.ServiceErrors = append(out.LogsSummary.ServiceErrors, logmodel.ServiceErrorCount{Namespace: a.ns, Service: a.name, Environment: "prod", Count: recent.logErrors, Minutes: w.logMinutes(a)})
			if !w.oldAgent {
				out.LogsSummary.ServiceErrorsAt = now
			}
		}
		if seen := a.entered.recent(recentSlots); a.host != "" && seen.calls > 0 {
			failed := 100 * float64(seen.errors) / float64(seen.calls)
			out.SLOIngress = append(out.SLOIngress, slomodel.IngressSLO{ServiceKey: a.ns + "/" + a.name, DisplayName: a.name, RPS: float64(seen.calls) / 300, SuccessRate: 100 - failed, ErrorRate: failed,
				AvgMs: seen.sumMs / float64(seen.calls), TotalRequests: seen.calls, TotalErrors: seen.errors})
		}
		row, ok := a.window.row(a)
		if !ok {
			continue
		}
		if !w.oldAgent {
			row.Minutes, out.APMServicesAt = a.window.minutes(w.filled), now
		}
		out.APMServices = append(out.APMServices, row)
		out.APMOperations = append(out.APMOperations, a.operationRows()...)
		out.APMTopology.Nodes = append(out.APMTopology.Nodes, apm.TopologyNode{Id: id(a), Name: a.name, Namespace: a.ns, Environment: "prod", Type: "service"})
		if !w.collectorStopped {
			out.RuntimeNow = append(out.RuntimeNow, w.runtime(a, now, row.RPS))
		}
		w.addDependencies(out.APMTopology, a, id(a), now)
		for _, name := range slices.Sorted(maps.Keys(a.calls)) {
			callee, calls := w.app(name), int64(float64(row.SpanCount)*a.calls[name])
			failed := int64(float64(calls) * float64(callee.window.errors) / float64(max(callee.window.calls, 1)))
			if alive, _ := w.capacity(callee, now); alive == 0 {
				failed = row.ErrorCount
			}
			out.APMTopology.Edges = append(out.APMTopology.Edges, apm.TopologyEdge{Source: id(a), Target: id(callee), CallCount: calls, ErrorRate: float64(failed) / float64(max(calls, 1))})
			out.APMTopology.CallerEdges = append(out.APMTopology.CallerEdges, apm.CallerEdge{Namespace: a.ns, Service: a.name, Environment: "prod", K8sNamespace: a.ns,
				PeerHost: name + "." + callee.ns + ".svc.cluster.local", Calls: calls, Errors: failed})
		}
	}
	out.PackMinutes()
	out.NodeAgentsInstalled = true
	if w.collectorStopped {
		return out
	}
	if warned := poisson(w.rng, 30); warned > 0 {
		out.LogsSummary.SeverityCounts["WARN"] = warned
	}
	for _, n := range w.nodes {
		if n.lostAt.IsZero() && !n.blind {
			defer n.addDataDisks(out, len(out.MetricsNodes), now)
			out.MetricsNodes = append(out.MetricsNodes, metrics.NodeMetrics{NodeName: n.name, Timestamp: now, PSI: metrics.NodePSI{CPUSomePct: math.Pow(n.cpu/100, 3) * 30, IOSomePct: 0.5 + 0.3*w.rng.Float64()},
				Disks: []metrics.NodeDisk{{Device: "/dev/sda2", MountPoint: "/", UsagePct: cmp.Or(n.disk, map[bool]float64{true: 96, false: 48 + now.Sub(w.born).Hours()*0.002}[n.fullDisk]), WriteIOPS: 20, AwaitWriteMs: 0.4 + 0.2*w.rng.Float64()}}})
		}
	}
	return out
}

// runtime 协程数随请求变，堆是垃圾回收的锯齿
func (w *sceneWorld) runtime(a *sceneApp, now time.Time, rps float64) apm.ServiceRuntimeNow {
	routines := 40 + 6*rps + 2*w.rng.NormFloat64()
	heap := (60 + 40*w.rng.Float64()) * a.heap.at(now, 1) * (1 << 20)
	latest := apm.ServiceRuntimeNow{Service: a.name, Namespace: a.ns, Language: "go", Goroutines: &routines, HeapBytes: &heap}
	if a.pool != nil {
		used, most, waiting := 2.0, 10.0, 0.0
		if a.pool.at(now, 0) > 0 {
			used, waiting = most, 4
		}
		latest.Pools = []apm.RuntimePoolNow{{Name: "db", Used: &used, Max: &most, Pending: &waiting}}
	}
	return latest
}
