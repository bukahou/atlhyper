package atlhyper_master

import (
	"encoding/json"
	"reflect"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	"AtlHyper/model/history"
	logmodel "AtlHyper/model/log"
	"AtlHyper/model/metrics"
	"AtlHyper/model/middleware"
	"AtlHyper/model/probe"
	"AtlHyper/model/slo"
)

// notSeeded 不写的：会改掉别的东西、或参数不是一条记录
var notSeeded = []string{}

// readSamples 样例里要写明的值：「类型.字段」→ 值；nil = 留空
var readSamples = map[string]any{
	"AIReport.Role": "analysis", "AIReport.Status": "completed", "AIReport.Findings": sampleJSON[model.InvestigationFindings](), "AIReport.InvestigationSteps": "[]",
	"AIReport.Proposals":  `[{"title":"重启 checkout","detail":"放掉占着的连接","change":{"kind":"restart","target":{"kind":"Deployment","namespace":"shop","name":"checkout"}}}]`,
	"GenAISpan.Operation": apm.GenAIOpChat,
	"AIOpsIncident.ID":    "inc-1", "AIOpsIncident.State": "incident", "AIOpsIncident.ResolvedAt": nil, "AIOpsIncident.CloseReason": "",
	"AIOpsIncidentEntity.EntityType": "pod", "AIOpsIncidentEntity.Role": "root_cause",
	"ActionPlan.ID": "plan-1", "AlertCondition.ID": "cond-1",
	"ActionPlan.ChangeJSON": `{"kind":"restart","target":{"kind":"Deployment","namespace":"shop","name":"checkout"}}`, "ActionPlan.BeforeJSON": "", "ActionPlan.CriteriaJSON": "[]",
	"ActionPlan.ReasonJSON": "", "ActionPlan.ApprovalGapsJSON": "[]", "ActionPlan.EvidenceJSON": "[]", "ActionPlan.Status": "proposed", "ActionPlan.Source": "analysis",
	"User.Role": 2, "User.Status": 1,
	"AIAutonomy.AllowlistJSON": `[{"change":"restart","targetKinds":["Deployment"]}]`,
	"Machine.ID":               "m-1", "Machine.Name": "backup-01", "Profile.ID": "profile-1", "CommandHistory.CommandID": "cmd-1", "MachineItemRef.Kind": "timer",
	"Machine.Collect": `{"logs":"all","docker":true,"files":["/var/log/app.log"]}`, "Machine.Installed": "", "Machine.SilentSince": nil, "Machine.SilentWith": "",
	"ActionPlanStep.UnmetJSON": "", "ActionPlanStep.DetailJSON": "", "Profile.Kind": "cpu", "Profile.TopJSON": `{"top":[{"name":"main.handle","self":10}],"total":{"value":10}}`,
	"IncidentPostmortem.Status": "draft", "IncidentPostmortem.TimesJSON": "", "IncidentPostmortem.ItemsJSON": `[{"text":"加一条磁盘告警","ownerUserId":1}]`,
	"IncidentPostmortem.SectionsJSON": `{"summary":"发生了什么","impact":"影响","rootCause":"根因","recovery":"怎么恢复的","improvements":["可以更好的"]}`,
	"ServiceColor.Color":              3, "HourStats.Scheme": 1,
	"MaintenanceWindow.Kind": "once", "NotifyReceiver.Type": "slack", "NotifyReceiver.Config": `{"webhookUrl":"https://example.com/page"}`, "Profile.TreeGz": gzipped(`{"name":"root","total":10,"self":0,"children":[{"name":"main.handle","total":10,"self":10}]}`), "DayStatsRow.Payload": []byte("{}"),
}

// sampleJSON 存成一列 JSON 的那种记录，填满
func sampleJSON[T any]() string {
	raw, err := json.Marshal(sampleOf[T](&sampler{now: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}))
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func gzipped(text string) []byte {
	out, err := common.GzipBytes([]byte(text))
	if err != nil {
		panic(err)
	}
	return out
}

// seedFixups 几处要与别的样例错开的参数：「仓库.方法」→ 怎么改
var seedFixups = map[string]func(args []reflect.Value){
	"ServiceAccount.Create": func(args []reflect.Value) { args[1].Interface().(*database.User).Username = "svc-report" },
}

// readParams 参数填什么：「路径 参数名」优先于「参数名」
var readParams = map[string]string{
	"cluster_id": readCluster, "clusterId": readCluster, "namespace": "shop", "name": "checkout", "service": "checkout", "node": "node-1",
	"/api/v2/plans/{id} id": "plan-1", "/api/v2/profiles/{id} id": "profile-1", "/api/v2/commands/{id} id": "cmd-1",
	"/api/v2/machines/{id} id": "m-1", "/api/v2/machines/{id}/history id": "m-1", "/api/v2/machines/{id}/programs id": "m-1",
	"/api/v2/aiops/incidents/{id} id": "inc-1", "/api/v2/aiops/incidents/{id}/chain id": "inc-1", "/api/v2/aiops/incidents/{id}/code-fixes id": "inc-1", "/api/v2/aiops/incidents/{id}/evidence id": "inc-1",
	"/api/v2/aiops/incidents/{id}/investigation id": "inc-1", "/api/v2/aiops/incidents/{id}/postmortem id": "inc-1", "/api/v2/aiops/incidents/{id}/programs id": "inc-1",
	"/api/v2/namespaces/detail name": "shop", "/api/v2/pods/detail name": "checkout-7c9f8d6b5-x2x4z", "/api/v2/observe/metrics/nodes/{name} name": "node-1", "/api/v2/node-metrics/{name}/programs name": "node-1",
	"/api/v2/node-metrics/{name}/history name": "node-1", "/api/v2/observe/metrics/pods/{namespace}/{name}/series name": "checkout-7c9f8d6b5-x2x4z", "/api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series kind": "deployment",
	"/api/v2/observe/traces/{id} id": "4bf92f3577b34da6a3ce929d0e0e4736", "/api/v2/capacity/forecasts/{key} key": "volume:shop:pvc", "/api/v2/observe/middleware/history id": "id",
	"/api/v2/insights/node key": "node-1", "/api/v2/insights/resource key": "pod:shop/checkout-7c9f8d6b5-x2x4z", "/api/v2/insights/service key": "shop/checkout", "/api/v2/insights/trace key": "4bf92f3577b34da6a3ce929d0e0e4736",
	"fingerprint": "616502f2becd33af", "traceId": "4bf92f3577b34da6a3ce929d0e0e4736", "spanId": "00f067aa0ba902b7", "operation": "POST /orders", "action": "restart",
	"path": "main.go", "line": "1", "sha": "0000000000000000000000000000000000000001", "provider": "google", "env": "prod",
	"id": "1", "host": "shop.example.com", "domain": "shop.example.com", "kind": "Deployment", "/api/v2/ops/preview kind": "deployment", "metric": "memory", "lane": "shop/pod/checkout-7c9f8d6b5-x2x4z", "q": "checkout",
}

// readNeeds 除了 cluster_id（每个都带）还要带哪几个参数才有内容 → 哪些接口；新加的接口要别的参数时在这里补
var readNeeds = map[string][]string{
	"action kind name namespace": {"/api/v2/ops/preview"},
	"domain":                     {"/api/v2/slo/domains/latency"},
	"host":                       {"/api/v2/slo/domains/errors", "/api/v2/slo/domains/history"},
	"id":                         {"/api/v2/observe/middleware/history"},
	"key":                        {"/api/v2/insights/node", "/api/v2/insights/resource", "/api/v2/insights/service", "/api/v2/insights/trace"},
	"kind name":                  {"/api/v2/events/by-resource"},
	"lane":                       {"/api/v2/aiops/incidents/{id}/evidence"},
	"line path service":          {"/api/v2/code/snippet"},
	"metric":                     {"/api/v2/observe/metrics/pods/{namespace}/{name}/series", "/api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series"},
	"name":                       {"/api/v2/namespaces/detail", "/api/v2/pvs/detail"},
	"name namespace":             {"/api/v2/configmaps/detail", "/api/v2/cronjobs/detail", "/api/v2/daemonsets/detail", "/api/v2/deployments/detail", "/api/v2/ingresses/detail", "/api/v2/jobs/detail", "/api/v2/limit-ranges/detail", "/api/v2/network-policies/detail", "/api/v2/pods/detail", "/api/v2/pvcs/detail", "/api/v2/resource-quotas/detail", "/api/v2/secrets/detail", "/api/v2/service-accounts/detail", "/api/v2/services/detail", "/api/v2/statefulsets/detail"},
	"namespace service":          {"/api/v2/code/changes", "/api/v2/profiles", "/api/v2/profiles/targets"},
	"node":                       {"/api/v2/pods/on-node"},
	"operation service":          {"/api/v2/observe/traces/operations/latency", "/api/v2/observe/traces/operations/requests"},
	"q":                          {"/api/v2/search"},
	"service":                    {"/api/v2/code/commits/{sha}", "/api/v2/code/history", "/api/v2/genai/calls/{traceId}/{spanId}", "/api/v2/genai/calls/{traceId}/{spanId}/content", "/api/v2/observe/traces/correlations"},
}

// stationAnswer 一种查询（动作/子动作）的样例结果，类型与 Station 送回来的相同
func (r *readRig) stationAnswer(key string) (any, bool) {
	s := r.samples
	answers := map[string]func() any{
		command.ActionGetLogs:          func() any { return "2000-01-01T00:00:00Z started\n" },
		command.ActionGetConfigMap:     func() any { return map[string]string{"app.yaml": "level: info"} },
		command.ActionGetSecret:        func() any { return map[string]string{"password": "placeholder-not-real"} },
		command.ActionQueryTraceDetail: func() any { return sampleOf[apm.TraceDetail](s) },
		command.ActionQueryMachineLogs: func() any { return sampleOf[command.MachineLogs](s) },
		command.ActionCheckConformance: func() any { return sampleOf[apm.ConformanceReport](s) },
		command.ActionQueryLogs:        func() any { return sampleOf[logmodel.QueryResult](s) },
	}
	for action, subs := range map[string]map[string]func() any{
		command.ActionQueryTraces: {
			command.TraceListTraces: func() any { return sampleOf[[]apm.TraceSummary](s) }, command.TraceListServices: func() any { return sampleOf[[]apm.APMService](s) },
			command.TraceCorrelations: func() any { return sampleOf[apm.CorrelationResult](s) }, command.TraceRequestBreakdown: func() any { return sampleOf[apm.RequestBreakdown](s) },
			command.TraceTopology: func() any { return sampleOf[apm.Topology](s) }, command.TraceListOperations: func() any { return sampleOf[[]apm.OperationStats](s) },
			command.TraceOperationLatency: func() any { return []apm.RequestStats{r.latencySample()} }, command.TraceOperationRequests: func() any { return sampleOf[[]apm.OperationRequest](s) },
			command.TraceHTTPStats: func() any { return sampleOf[[]apm.HTTPStats](s) }, command.TraceDBStats: func() any { return sampleOf[[]apm.DBOperationStats](s) },
			command.TraceErrorGroups: func() any { return sampleOf[apm.ErrorGroupsResult](s) }, command.TraceServiceSeries: func() any { return sampleOf[apm.ServiceTimeSeries](s) },
			command.TraceEdgeSeries: func() any { return sampleOf[apm.EdgeSeries](s) }, command.TraceServicesSeries: func() any { return sampleOf[apm.ServicesTimeSeries](s) },
			command.TraceHourStats: func() any { return sampleOf[apm.HourStats](s) }, command.TraceGenAIUses: func() any { return sampleOf[[]apm.GenAIDailyUsage](s) },
			command.TraceGenAICalls: func() any { return sampleOf[apm.GenAICallList](s) }, command.TraceGenAICall: func() any { return sampleOf[apm.GenAICallSpans](s) },
			command.TraceGenAIContent: func() any { return sampleOf[apm.GenAICallSpans](s) },
		},
		command.ActionQueryLogs: {command.LogsHistogram: func() any { return sampleOf[logmodel.HistogramResult](s) }, command.LogsHourStats: func() any { return sampleOf[logmodel.HourStats](s) }},
		command.ActionQueryMetrics: {
			command.MetricsSummary: func() any { return sampleOf[metrics.Summary](s) }, command.MetricsListAll: func() any { return sampleOf[[]metrics.NodeMetrics](s) },
			command.MetricsGetNode: func() any { return sampleOf[metrics.NodeMetrics](s) }, command.MetricsGetSeries: func() any { return sampleOf[[]metrics.Point](s) },
			command.MetricsGetHistory: func() any {
				point := sampleOf[[]metrics.Point](s)
				return map[string][]metrics.Point{"cpu": point, "memory": point, "disk": point, "temp": point}
			},
			command.MetricsCapacityDaily: func() any { return sampleOf[metrics.CapacityDaily](s) }, command.MetricsCapacityUsage: func() any { return sampleOf[[]metrics.ContainerUsage](s) },
			command.MetricsGetRuntime: func() any { return sampleOf[apm.RuntimeData](s) }, command.MetricsGetPodSeries: func() any { return sampleOf[metrics.PodSeries](s) },
			command.MetricsGetWorkloadSeries: func() any { return sampleOf[metrics.PodSeries](s) }, command.MetricsVolumeSeries: func() any { return sampleOf[[]metrics.VolumeSeries](s) },
			command.MetricsMiddlewareHistory: func() any { return sampleOf[[]middleware.Curve](s) }, command.MetricsProgramUsage: func() any { return sampleOf[metrics.ProgramUsage](s) },
			command.MetricsNodeDiskFullest: func() any { return sampleOf[[]metrics.Point](s) }, command.MetricsHourStats: func() any { return sampleOf[history.HourStats](s) },
			command.MetricsIngressSeries: func() any { return sampleOf[[]slo.SLOHistoryPoint](s) },
		},
		command.ActionQueryProbes: {
			command.ProbesLatest: func() any { return sampleOf[[]probe.HostLatest](s) }, command.ProbesBars: func() any { return sampleOf[[]probe.HostBuckets](s) },
			command.ProbesSeries: func() any { return sampleOf[[]probe.HostBuckets](s) }, command.ProbesLastFailure: func() any { return sampleOf[[]probe.Attempt](s) },
			command.ProbesFirstOpened: func() any { return sampleOf[[]probe.FirstOpened](s) },
		},
	} {
		for sub, answer := range subs {
			answers[action+"/"+sub] = answer
		}
	}
	if answer, ok := answers[key]; ok {
		return answer(), true
	}
	return nil, false
}

// latencySample 一段时间里的请求，耗时分布是真的编码（填出来的解不开）
func (r *readRig) latencySample() apm.RequestStats {
	const ns = 120_000_000
	encoded, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(ns)}, []uint64{20})
	if err != nil {
		panic(err)
	}
	return apm.RequestStats{Count: 20, SumNs: 20 * ns, MinNs: ns, MaxNs: ns, Latency: encoded}
}

// tidySnapshot 键是约定好的几个词、填不出来的地方
func tidySnapshot(snap *cluster.ClusterSnapshot) {
	const machine = "backup-01" // 与登记的那一台同名
	snap.OTel.Machines[0].NodeName, snap.OTel.MachineScripts[0].Machine, snap.OTel.MachineContainers[0].Machine = machine, machine, machine
	window := snap.OTel.SLOWindows["app"]
	snap.OTel.SLOWindows = map[string]*slo.SLOWindowData{"1d": window, "7d": window, "30d": window}
}
