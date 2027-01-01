package storetest

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/model"
	"AtlHyper/atlhyper_station/repository"
	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	historyquery "AtlHyper/atlhyper_station/repository/ch/query/history"
	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	machinequery "AtlHyper/atlhyper_station/repository/ch/query/machine"
	middlewarequery "AtlHyper/atlhyper_station/repository/ch/query/middleware"
	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	podquery "AtlHyper/atlhyper_station/repository/ch/query/pod"
	probequery "AtlHyper/atlhyper_station/repository/ch/query/probe"
	tracequery "AtlHyper/atlhyper_station/repository/ch/query/trace"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/atlhyper_station/testutil/mock"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
	"AtlHyper/model/metrics"
)

// 送进去的数据里用的名字，查询按它们筛
const (
	clusterName = "storetest"
	nodeName    = "node-1"
	nodeIP      = "192.0.2.10"
	namespace   = "shop"
	service     = "checkout"
	podName     = "checkout-5d8f7c9b6-abcde"
	container   = "app"
	claim       = "data"
	probedHost  = "shop.example.com"
	// machineOnceName 外面的机器（见 machines_test.go）
	machineOnceName = "backup-01"
	environment     = "prod"
	traceID         = "0af7651916cd43dd8448eb211c80319c"
	genAITraceID    = "4bf92f3577b34da6a3ce929d0e0e4736"
)

// call 一种调法
type call struct {
	run func(ctx context.Context) (any, error)
	// empty 为什么这里读回空的也对；空串 = 一定要读得回东西
	empty string
}

func one(run func(ctx context.Context) (any, error)) []call { return []call{{run: run}} }

// two 两个返回值以外还有一个的
func two[A, B any](a A, _ B, err error) (any, error) { return a, err }

func anyOf[T any](v T, err error) (any, error) { return v, err }

// does 没有返回值的：能跑完、语句都能执行就行
func does(run func(ctx context.Context)) []call {
	return []call{{run: func(ctx context.Context) (any, error) { run(ctx); return nil, nil }, empty: "没有返回值"}}
}

func nodes() repository.NodeRepository {
	return &mock.NodeRepository{ListFn: func(context.Context, model.ListOptions) ([]cluster.Node, error) {
		n := cluster.Node{Summary: cluster.NodeSummary{Name: nodeName}, Addresses: cluster.NodeAddresses{InternalIP: nodeIP}}
		return []cluster.Node{n}, nil
	}}
}

// repo 一个仓库与它对外的类型：几个仓库可以是同一个实现，对外的方法各是各的
type repo struct {
	value   any
	outward reflect.Type
}

func as[T any](v T) repo { return repo{v, reflect.TypeFor[T]()} }

// constructors 查 ClickHouse 的各个仓库，名字是它的构造函数
func constructors(client sdk.ClickHouseClient) map[string]repo {
	return map[string]repo{
		"NewSLOQueryRepository":          as(ingressquery.NewSLOQueryRepository(client, traefikBackends{})),
		"NewServiceWorkloadRepository":   as(tracequery.NewServiceWorkloadRepository(client)),
		"NewMachineLogRepository":        as(machinequery.NewMachineLogRepository(client)),
		"NewMachineContainerRepository":  as(machinequery.NewMachineContainerRepository(client)),
		"NewMachineScriptRepository":     as(machinequery.NewMachineScriptRepository(client)),
		"NewMetricsQueryRepository":      as(nodequery.NewMetricsQueryRepository(client, nodes())),
		"NewConformanceRepository":       as(checkquery.NewConformanceRepository(client)),
		"NewLogQueryRepository":          as(logquery.NewLogQueryRepository(client)),
		"NewRuntimeQueryRepository":      as(tracequery.NewRuntimeQueryRepository(client)),
		"NewPodSeriesQueryRepository":    as(podquery.NewPodSeriesQueryRepository(client)),
		"NewCollectorIntakeRepository":   as(checkquery.NewCollectorIntakeRepository(client)),
		"NewCapacityQueryRepository":     as(podquery.NewCapacityQueryRepository(client, nodes())),
		"NewPacketDropRepository":        as(podquery.NewPacketDropRepository(client)),
		"NewMiddlewareRepository":        as(middlewarequery.NewMiddlewareRepository(client)),
		"NewMiddlewareHistoryRepository": as(middlewarequery.NewMiddlewareHistoryRepository(client)),
		"NewStoredDataRepository":        as(checkquery.NewStoredDataRepository(client)),
		"NewTraceQueryRepository":        as(tracequery.NewTraceQueryRepository(client)),
		"NewSiteHistoryRepository":       as(ingressquery.NewSiteHistoryRepository(client)),
		"NewGenAIQueryRepository":        as(tracequery.NewGenAIQueryRepository(client)),
		"NewFreshnessQueryRepository":    as(checkquery.NewFreshnessQueryRepository(client)),
		"NewProbeQueryRepository":        as(probequery.NewProbeQueryRepository(client)),
		"NewStoreGate":                   as(checkquery.NewStoreGate(client)),
		"NewHourStatsRepository":         as(historyquery.NewHourStatsRepository(client)),
		"NewHistoryHoursRepository":      as(historyquery.NewHistoryHoursRepository(client, nodes(), traefikBackends{})),
	}
}

// traefikBackends 假的入口里 Traefik 写的那一个后端名
type traefikBackends struct{}

func (traefikBackends) BackendNames(context.Context) (repository.BackendNames, error) {
	return traefikBackends{}, nil
}
func (traefikBackends) ServiceOf(backend string) (string, bool) {
	return "shop/orders", backend == "shop-orders-8080@kubernetes"
}

// calls 每个方法怎么调：「构造函数.方法」或包里直接收客户端的函数名 → 几种调法。now 是数据送完的时刻
func calls(client sdk.ClickHouseClient, now time.Time) map[string][]call {
	repos := constructors(client)
	slo := repos["NewSLOQueryRepository"].value.(repository.SLOQueryRepository)
	trace := repos["NewTraceQueryRepository"].value.(repository.TraceQueryRepository)
	metric := repos["NewMetricsQueryRepository"].value.(repository.MetricsQueryRepository)
	capacity := repos["NewCapacityQueryRepository"].value.(repository.CapacityQueryRepository)
	logs := repos["NewLogQueryRepository"].value.(repository.LogQueryRepository)
	genAI := repos["NewGenAIQueryRepository"].value.(repository.GenAIQueryRepository)
	runtime := repos["NewRuntimeQueryRepository"].value.(repository.RuntimeQueryRepository)
	pods := repos["NewPodSeriesQueryRepository"].value.(repository.PodSeriesQueryRepository)
	probes := repos["NewProbeQueryRepository"].value.(repository.ProbeQueryRepository)
	hours := repos["NewHourStatsRepository"].value.(repository.HourStatsRepository)
	history := repos["NewHistoryHoursRepository"].value.(repository.HistoryHoursRepository)
	stored := repos["NewStoredDataRepository"].value.(repository.StoredDataRepository)
	gate := repos["NewStoreGate"].value.(*checkquery.StoreGate)

	from, start, end := now.Add(-time.Hour), now.Add(-time.Hour).Format(time.RFC3339), now.Add(time.Minute).Format(time.RFC3339)
	prod := environment
	scope := apm.ServiceScope{Namespace: namespace, Env: &prod}
	group := apm.EnvGroupOf(namespace, environment) // 按组筛：送进去的都在这一组里，读得回来才算条件认得对
	hour := repository.HourStatsQuery{Ranges: []command.HourRange{{From: now.Truncate(time.Hour).Add(-time.Hour), To: now.Truncate(time.Hour).Add(time.Hour)}}}
	hourOf := func(parts ...string) repository.HourStatsQuery { q := hour; q.Parts = parts; return q }
	lastHour, probeRange := time.Hour, repository.ProbeRange{Since: time.Hour}
	objects := checkquery.ContractObjects{Nodes: nodes(), Pods: &mock.PodRepository{}, Volumes: &mock.PersistentVolumeRepository{}, NodeAgentsSince: from}
	owners := []metrics.PodOwner{{Name: "checkout-5d8f7c9b6"}}

	return map[string][]call{
		"NewSLOQueryRepository.ListIngressSLO":         one(func(ctx context.Context) (any, error) { return two(slo.ListIngressSLO(ctx, lastHour)) }),
		"NewSLOQueryRepository.ListIngressSLOPrevious": {{run: func(ctx context.Context) (any, error) { return anyOf(slo.ListIngressSLOPrevious(ctx, lastHour)) }, empty: "上一个小时还没有数据"}},
		"NewSLOQueryRepository.GetIngressSLOHistory": one(func(ctx context.Context) (any, error) {
			return anyOf(slo.GetIngressSLOHistory(ctx, lastHour, 5*time.Minute))
		}),
		"NewSLOQueryRepository.IngressSeries": one(func(ctx context.Context) (any, error) {
			return anyOf(slo.IngressSeries(ctx, from, now.Add(time.Minute), time.Minute))
		}),
		"NewSiteHistoryRepository.SiteHistory": one(func(ctx context.Context) (any, error) {
			return anyOf(repos["NewSiteHistoryRepository"].value.(repository.SiteHistoryRepository).SiteHistory(ctx, now, 15))
		}),

		"NewServiceWorkloadRepository.ListServiceWorkloads": one(func(ctx context.Context) (any, error) {
			return anyOf(repos["NewServiceWorkloadRepository"].value.(repository.ServiceWorkloadRepository).ListServiceWorkloads(ctx, 24*time.Hour))
		}),
		"NewConformanceRepository.CheckConformance": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(repos["NewConformanceRepository"].value.(repository.ConformanceRepository).CheckConformance(ctx, from, now.Add(time.Minute), ""))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(repos["NewConformanceRepository"].value.(repository.ConformanceRepository).CheckConformance(ctx, from, now.Add(time.Minute), service))
			}},
		},

		"NewTraceQueryRepository.ListTraces": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.ListTraces(ctx, "", apm.ServiceScope{}, "", 0, 50, lastHour, "", "", "", "", ""))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.ListTraces(ctx, service, scope, "POST /orders", 1, 50, lastHour, "duration_desc", start, end, "5xx", "POST"))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.ListTraces(ctx, service, scope, "", 0, 50, lastHour, "", start, end, "503", ""))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.ListTraces(ctx, "", apm.ServiceScope{EnvGroup: group}, "", 0, 50, lastHour, "", "", "", "", ""))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.ListTraces(ctx, service, apm.ServiceScope{EnvGroup: group}, "", 0, 50, lastHour, "", "", "", "", ""))
			}},
		},
		"NewTraceQueryRepository.OperationLatency": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.OperationLatency(ctx, command.QueryTracesParams{Service: service, Namespace: namespace, Env: &prod, Operation: "POST /orders"}, lastHour))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.OperationLatency(ctx, command.QueryTracesParams{Service: service, EnvGroup: group, Operation: "POST /orders", TimeWindow: command.TimeWindow{StartTime: start, EndTime: end}}, lastHour))
			}},
		},
		"NewTraceQueryRepository.OperationRequests": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.OperationRequests(ctx, command.QueryTracesParams{Service: service, Namespace: namespace, Env: &prod, Operation: "POST /orders", MinDurationMs: 1,
					TraceOperationParams: command.TraceOperationParams{MaxDurationMs: 3_600_000}}, 10, lastHour))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.OperationRequests(ctx, command.QueryTracesParams{Service: service, EnvGroup: group, Operation: "POST /orders", TimeWindow: command.TimeWindow{StartTime: start, EndTime: end},
					TraceOperationParams: command.TraceOperationParams{FailedOnly: true}}, 10, lastHour))
			}},
		},
		"NewTraceQueryRepository.GetTraceDetail": one(func(ctx context.Context) (any, error) { return anyOf(trace.GetTraceDetail(ctx, traceID)) }),
		"NewTraceQueryRepository.ListServices": {
			{run: func(ctx context.Context) (any, error) { return anyOf(trace.ListServices(ctx, lastHour, "", "")) }},
			{run: func(ctx context.Context) (any, error) { return anyOf(trace.ListServices(ctx, lastHour, start, end)) }},
		},
		"NewTraceQueryRepository.ListServicesByMinute": one(func(ctx context.Context) (any, error) { return anyOf(trace.ListServicesByMinute(ctx, 15*time.Minute)) }),
		"NewTraceQueryRepository.GetTopology":          one(func(ctx context.Context) (any, error) { return anyOf(trace.GetTopology(ctx, lastHour, start, end)) }),
		"NewTraceQueryRepository.GetTopologyByMinute":  one(func(ctx context.Context) (any, error) { return anyOf(trace.GetTopologyByMinute(ctx, 15*time.Minute)) }),
		"NewTraceQueryRepository.ListOperations":       one(func(ctx context.Context) (any, error) { return anyOf(trace.ListOperations(ctx, lastHour, start, end)) }),
		"NewTraceQueryRepository.GetHTTPStats": one(func(ctx context.Context) (any, error) {
			return anyOf(trace.GetHTTPStats(ctx, service, scope, lastHour, start, end))
		}),
		"NewTraceQueryRepository.GetDBStats": one(func(ctx context.Context) (any, error) {
			return anyOf(trace.GetDBStats(ctx, service, scope, lastHour, start, end))
		}),
		"NewTraceQueryRepository.GetServiceTimeSeries": one(func(ctx context.Context) (any, error) {
			return anyOf(trace.GetServiceTimeSeries(ctx, service, scope, lastHour, start, end, 60))
		}),
		"NewTraceQueryRepository.GetEdgeSeries": {
			{run: func(ctx context.Context) (any, error) { return anyOf(trace.GetEdgeSeries(ctx, "", start, end, 60)) }},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetEdgeSeries(ctx, namespace, start, end, 60))
			}},
		},
		"NewTraceQueryRepository.ListServicesTimeSeries": one(func(ctx context.Context) (any, error) {
			return anyOf(trace.ListServicesTimeSeries(ctx, lastHour, start, end))
		}),
		"NewTraceQueryRepository.GetTraceCorrelations": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetTraceCorrelations(ctx, service, scope, "", "failure", lastHour, start, end))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetTraceCorrelations(ctx, service, scope, "POST /orders", "latency", lastHour, "", ""))
			}},
		},
		"NewTraceQueryRepository.GetRequestBreakdown": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetRequestBreakdown(ctx, repository.RequestBreakdownQuery{Service: service, Scope: scope, Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetRequestBreakdown(ctx, repository.RequestBreakdownQuery{Service: service, Operation: "POST /orders", StartTime: start, EndTime: end}))
			}},
		},
		"NewTraceQueryRepository.GetErrorGroups": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetErrorGroups(ctx, repository.ErrorGroupsQuery{From: from, To: now.Add(time.Minute), Series: true, BaselineDays: 2, Samples: 2, Limit: 20}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetErrorGroups(ctx, repository.ErrorGroupsQuery{From: from, To: now.Add(time.Minute), Service: service, Operation: "POST /orders", ErrorType: "PaymentError", Class: "",
					Namespace: namespace, Env: &prod, Group: true, Series: true, Samples: 1, Limit: 5, NoRequests: true, StepSeconds: 60}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(trace.GetErrorGroups(ctx, repository.ErrorGroupsQuery{From: from, To: now.Add(time.Minute), Samples: 1, Limit: 5, EventTypesOnly: true}))
			}},
		},

		"NewLogQueryRepository.QueryLogs": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryLogs(ctx, repository.LogQueryOptions{Limit: 20, Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryLogs(ctx, repository.LogQueryOptions{Query: "payment", Service: service, Namespace: namespace, Env: &prod, Level: "error", TraceId: traceID, Limit: 20, Since: lastHour, StartTime: start, EndTime: end}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryLogs(ctx, repository.LogQueryOptions{AppOnly: true, ExcludeNamespaces: []string{"billing"}, Limit: 20, Offset: 1, Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryLogs(ctx, repository.LogQueryOptions{EnvGroup: group, Limit: 20, Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) { // 只看容器输出：没有服务名的那些
				return anyOf(logs.QueryLogs(ctx, repository.LogQueryOptions{ContainerOnly: true, Limit: 20, Since: lastHour}))
			}},
		},
		"NewLogQueryRepository.QueryHistogram": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryHistogram(ctx, repository.LogQueryOptions{Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryHistogram(ctx, repository.LogQueryOptions{Service: service, Namespace: namespace, Env: &prod, StartTime: start, EndTime: end, AppOnly: true}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryHistogram(ctx, repository.LogQueryOptions{EnvGroup: group, Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(logs.QueryHistogram(ctx, repository.LogQueryOptions{ContainerOnly: true, Since: lastHour}))
			}},
		},
		"NewLogQueryRepository.GetSummary": one(func(ctx context.Context) (any, error) { return anyOf(logs.GetSummary(ctx)) }),

		"NewGenAIQueryRepository.ListCalls": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(genAI.ListCalls(ctx, repository.GenAIQueryOptions{Since: lastHour}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(genAI.ListCalls(ctx, repository.GenAIQueryOptions{Service: "assistant", Namespace: namespace, Agent: "helper", Env: &prod, StartTime: start, EndTime: end, Limit: 5}))
			}},
		},
		"NewGenAIQueryRepository.DailyUsage": one(func(ctx context.Context) (any, error) {
			return anyOf(genAI.DailyUsage(ctx, repository.GenAIQueryOptions{Since: lastHour, TZ: "Asia/Tokyo"}))
		}),
		"NewGenAIQueryRepository.GetCall": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(genAI.GetCall(ctx, genAITraceID, "assistant", false))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(genAI.GetCall(ctx, genAITraceID, "assistant", true))
			}},
		},

		"NewRuntimeQueryRepository.GetRuntime": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(runtime.GetRuntime(ctx, service, "", nil, lastHour, "", ""))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(runtime.GetRuntime(ctx, service, namespace, &prod, lastHour, start, end))
			}},
		},
		"NewRuntimeQueryRepository.LatestRuntimeByService": one(func(ctx context.Context) (any, error) { return anyOf(runtime.LatestRuntimeByService(ctx)) }),

		"NewMetricsQueryRepository.ListAllNodeMetrics": one(func(ctx context.Context) (any, error) { return anyOf(metric.ListAllNodeMetrics(ctx)) }),
		"NewMetricsQueryRepository.ListMachineMetrics": one(func(ctx context.Context) (any, error) { return anyOf(metric.ListMachineMetrics(ctx)) }),
		"NewMachineContainerRepository.ListMachineContainers": one(func(ctx context.Context) (any, error) {
			return anyOf(machinequery.NewMachineContainerRepository(client).ListMachineContainers(ctx))
		}),
		"NewMachineLogRepository.QueryMachineLogs": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(machinequery.NewMachineLogRepository(client).QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineOnceName, TimeWindow: command.TimeWindow{Since: "1h"}, Overview: true}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(machinequery.NewMachineLogRepository(client).QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineOnceName, Source: "container", Origin: "shop-web", Level: "error", Query: "refused", Limit: 5, Offset: 0,
					TimeWindow: command.TimeWindow{StartTime: now.Add(-time.Hour).Format(time.RFC3339), EndTime: now.Add(time.Hour).Format(time.RFC3339)}}))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(machinequery.NewMachineLogRepository(client).QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineOnceName, Level: "other", TimeWindow: command.TimeWindow{Since: "1h"}}))
			}},
		},
		"NewMachineScriptRepository.ListMachineScripts": one(func(ctx context.Context) (any, error) {
			return anyOf(machinequery.NewMachineScriptRepository(client).ListMachineScripts(ctx))
		}),
		"NewMetricsQueryRepository.GetNodeMetrics": one(func(ctx context.Context) (any, error) { return anyOf(metric.GetNodeMetrics(ctx, nodeName)) }),
		"NewMetricsQueryRepository.GetNodeMetricsSeries": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(metric.GetNodeMetricsSeries(ctx, nodeName, "node_load1", lastHour))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(metric.GetNodeMetricsSeries(ctx, nodeName, "node_cpu_seconds_total", lastHour))
			}},
		},
		"NewMetricsQueryRepository.GetMetricsSummary": one(func(ctx context.Context) (any, error) { return anyOf(metric.GetMetricsSummary(ctx)) }),
		"NewMetricsQueryRepository.GetNodeMetricsHistory": one(func(ctx context.Context) (any, error) {
			return anyOf(metric.GetNodeMetricsHistory(ctx, nodeName, time.Now().Add(-lastHour), time.Now()))
		}),
		"NewMetricsQueryRepository.ProgramUsage": one(func(ctx context.Context) (any, error) {
			return anyOf(metric.ProgramUsage(ctx, nodeName, time.Now().Add(-lastHour), time.Now()))
		}),
		"NewMetricsQueryRepository.GetNodeDiskFullestHistory": one(func(ctx context.Context) (any, error) {
			return anyOf(metric.GetNodeDiskFullestHistory(ctx, nodeName, lastHour))
		}),

		"NewCapacityQueryRepository.CapacityDaily": one(func(ctx context.Context) (any, error) { return anyOf(capacity.CapacityDaily(ctx, 7*24*time.Hour)) }),
		"NewCapacityQueryRepository.CapacityUsage": one(func(ctx context.Context) (any, error) { return anyOf(capacity.CapacityUsage(ctx, 24*time.Hour)) }),
		"NewCapacityQueryRepository.VolumeSeries": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(capacity.VolumeSeries(ctx, namespace, "", lastHour, time.Minute))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(capacity.VolumeSeries(ctx, namespace, claim, lastHour, time.Minute))
			}},
		},
		"NewCapacityQueryRepository.LatestVolumeUsage": one(func(ctx context.Context) (any, error) { return anyOf(capacity.LatestVolumeUsage(ctx)) }),
		"NewPodSeriesQueryRepository.PodSeries": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(pods.PodSeries(ctx, namespace, podName, metrics.PodMetricCPU, from, now.Add(time.Minute), time.Minute))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(pods.PodSeries(ctx, namespace, podName, metrics.PodMetricMemory, from, now.Add(time.Minute), time.Minute))
			}},
		},
		"NewPodSeriesQueryRepository.WorkloadSeries": one(func(ctx context.Context) (any, error) {
			return anyOf(pods.WorkloadSeries(ctx, namespace, owners, metrics.PodMetricCPU, from, now.Add(time.Minute), time.Minute))
		}),
		"NewMiddlewareRepository.RecentSamples": {{run: func(ctx context.Context) (any, error) {
			return anyOf(repos["NewMiddlewareRepository"].value.(repository.MiddlewareRepository).RecentSamples(ctx))
		}}},
		"NewMiddlewareHistoryRepository.MiddlewareHistory": {{run: func(ctx context.Context) (any, error) {
			return anyOf(repos["NewMiddlewareHistoryRepository"].value.(repository.MiddlewareHistoryRepository).MiddlewareHistory(ctx, namespace, []string{"cache-0"}, time.Now().Add(-lastHour), time.Now()))
		}}},
		"NewMiddlewareRepository.UsualEvicted": {{run: func(ctx context.Context) (any, error) {
			return anyOf(repos["NewMiddlewareRepository"].value.(repository.MiddlewareRepository).UsualEvicted(ctx))
		}}},
		"NewMiddlewareRepository.RecentCalls": {{run: func(ctx context.Context) (any, error) {
			return anyOf(repos["NewMiddlewareRepository"].value.(repository.MiddlewareRepository).RecentCalls(ctx))
		}}},
		"NewPacketDropRepository.RecentPacketDrops": {{run: func(ctx context.Context) (any, error) {
			return anyOf(repos["NewPacketDropRepository"].value.(repository.PacketDropRepository).RecentPacketDrops(ctx))
		}, empty: "这里没有 Cilium 的丢包可抓"}},
		"NewCollectorIntakeRepository.RecentTelemetryIntake": one(func(ctx context.Context) (any, error) {
			intake, err := repos["NewCollectorIntakeRepository"].value.(repository.TelemetryIntakeRepository).RecentTelemetryIntake(ctx)
			return intake != nil && !intake.QueueAt.IsZero(), err // 队列空着、什么都没丢是常态：读到了哪一刻的就算读到
		}),
		"NewStoredDataRepository.LogSources":     one(func(ctx context.Context) (any, error) { return anyOf(stored.LogSources(ctx, lastHour)) }),
		"NewStoredDataRepository.IngressScrapes": one(func(ctx context.Context) (any, error) { return anyOf(stored.IngressScrapes(ctx, lastHour)) }),
		"NewStoredDataRepository.StoreUsage":     one(func(ctx context.Context) (any, error) { return anyOf(stored.StoreUsage(ctx)) }),
		"NewFreshnessQueryRepository.GetSignalFreshness": one(func(ctx context.Context) (any, error) {
			return anyOf(repos["NewFreshnessQueryRepository"].value.(repository.FreshnessQueryRepository).GetSignalFreshness(ctx))
		}),
		"NewStoreGate.Ready": one(func(ctx context.Context) (any, error) { return gate.Ready(ctx), nil }),
		"NewStoreGate.Wait":  one(func(ctx context.Context) (any, error) { return gate.Wait(ctx, time.Second), nil }),

		"NewHourStatsRepository.TraceHours": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(hours.TraceHours(ctx, hourOf(apm.HourPartCounts, apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls)))
			}},
			{run: func(ctx context.Context) (any, error) {
				q := hourOf(apm.HourPartCounts, apm.HourPartServices)
				q.Background = true
				return anyOf(hours.TraceHours(ctx, q))
			}},
		},
		"NewHourStatsRepository.LogHours": one(func(ctx context.Context) (any, error) {
			return anyOf(hours.LogHours(ctx, hourOf(logmodel.HourPartCounts, logmodel.HourPartLevels)))
		}),
		"NewHistoryHoursRepository.MachineHours": {
			{run: func(ctx context.Context) (any, error) {
				hours, _, err := history.MachineHours(ctx, hour.Ranges[0], false)
				return anyOf(hours, err)
			}},
			{run: func(ctx context.Context) (any, error) {
				hours, _, err := history.MachineHours(ctx, hour.Ranges[0], true)
				return anyOf(hours, err)
			}},
		},
		"NewHistoryHoursRepository.SiteHours":     one(func(ctx context.Context) (any, error) { return anyOf(history.SiteHours(ctx, hour.Ranges[0])) }),
		"NewHistoryHoursRepository.MachineCounts": one(func(ctx context.Context) (any, error) { return anyOf(history.MachineCounts(ctx, hour.Ranges[0])) }),
		"NewHistoryHoursRepository.SiteCounts":    one(func(ctx context.Context) (any, error) { return anyOf(history.SiteCounts(ctx, hour.Ranges[0])) }),

		"NewProbeQueryRepository.Latest": one(func(ctx context.Context) (any, error) { return anyOf(probes.Latest(ctx, clusterName, lastHour, 3)) }),
		"NewProbeQueryRepository.Buckets": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(probes.Buckets(ctx, clusterName, "", probeRange, time.Minute, false))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(probes.Buckets(ctx, clusterName, probedHost, repository.ProbeRange{From: from, To: now.Add(time.Minute)}, time.Minute, true))
			}},
		},
		"NewProbeQueryRepository.LastFailure": one(func(ctx context.Context) (any, error) {
			return anyOf(probes.LastFailure(ctx, clusterName, probedHost, probeRange, "2xx"))
		}),
		"NewProbeQueryRepository.FirstOpened": one(func(ctx context.Context) (any, error) { return anyOf(probes.FirstOpened(ctx, clusterName, probeRange)) }),
		"NewProbeQueryRepository.OpenedOverHTTPS": one(func(ctx context.Context) (any, error) {
			return anyOf(probes.OpenedOverHTTPS(ctx, clusterName, lastHour))
		}),
		"NewProbeQueryRepository.CountResponses": {
			{run: func(ctx context.Context) (any, error) { return anyOf(probes.CountResponses(ctx, lastHour, false)) }},
			{run: func(ctx context.Context) (any, error) { return anyOf(probes.CountResponses(ctx, lastHour, true)) }, empty: "上一个小时还没有数据"},
		},
		"NewProbeQueryRepository.ResponsesBySlot": one(func(ctx context.Context) (any, error) {
			return anyOf(probes.ResponsesBySlot(ctx, lastHour, 5*time.Minute))
		}),
		"NewProbeQueryRepository.ResponsesInRange": one(func(ctx context.Context) (any, error) {
			return anyOf(probes.ResponsesInRange(ctx, repository.ProbeRange{From: from, To: now.Add(time.Minute)}, time.Hour))
		}),
		"NewProbeQueryRepository.DurationsInRange": one(func(ctx context.Context) (any, error) {
			return anyOf(probes.DurationsInRange(ctx, repository.ProbeRange{From: from, To: now.Add(time.Minute)}, []float64{5, 50, 500}, time.Hour))
		}),
		"NewProbeQueryRepository.Durations": {
			{run: func(ctx context.Context) (any, error) {
				return anyOf(probes.Durations(ctx, lastHour, false, []float64{5, 50, 500}, 0))
			}},
			{run: func(ctx context.Context) (any, error) {
				return anyOf(probes.Durations(ctx, lastHour, false, []float64{5, 50, 500}, 5*time.Minute))
			}},
		},

		"VerifyMetricsCollected":      does(func(ctx context.Context) { checkquery.VerifyMetricsCollected(ctx, client, true) }),
		"VerifyOptionalSignals":       does(func(ctx context.Context) { checkquery.VerifyOptionalSignals(ctx, client) }),
		"VerifyKubeletStatsCollected": does(func(ctx context.Context) { checkquery.VerifyKubeletStatsCollected(ctx, client, objects) }),
		"VerifyEnumContracts":         does(func(ctx context.Context) { checkquery.VerifyEnumContracts(ctx, client) }),
		"VerifyNodeHostIDs":           does(func(ctx context.Context) { checkquery.VerifyNodeHostIDs(ctx, client, nodes()) }),
		"VerifyProbeMetricsCollected": does(func(ctx context.Context) { checkquery.VerifyProbeMetricsCollected(ctx, client) }),
		"NodeNamesByIP":               does(func(ctx context.Context) { _, _ = nodequery.NodeNamesByIP(client, nodes())(ctx) }),
		"QueryActiveHostIDs":          one(func(ctx context.Context) (any, error) { return anyOf(nodequery.QueryActiveHostIDs(ctx, client)) }),
		"IngressHistoryOf": does(func(ctx context.Context) {
			_, _, _ = ingressquery.IngressHistoryOf(client, traefikBackends{})(ctx, "AND TimeUnix >= now() - INTERVAL 3600 SECOND", nil, 60)
		}),
		// 这两个自己一直循环：给一个就要到点的时限，跑得完头一轮
		"RunEnumContractChecks": does(func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			checkquery.RunEnumContractChecks(ctx, client, objects, 0, time.Hour)
		}),
		"RunProbeContractChecks": does(func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			checkquery.RunProbeContractChecks(ctx, client, time.Hour)
		}),
	}
}

// exportedWithClient 查库的各个包里对外的、收 ClickHouse 客户端的函数
func exportedWithClient(t *testing.T) []string {
	t.Helper()
	dirs := []string{".."}
	if err := filepath.WalkDir("../query", func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() != "querytest" {
			dirs = append(dirs, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, dir := range dirs {
		packages, err := parser.ParseDir(token.NewFileSet(), dir, func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range packages {
			for _, file := range p.Files {
				for _, d := range file.Decls {
					if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.IsExported() && takesClient(f) {
						out = append(out, f.Name.Name)
					}
				}
			}
		}
	}
	return out
}

func takesClient(f *ast.FuncDecl) bool {
	return slices.ContainsFunc(f.Type.Params.List, func(p *ast.Field) bool {
		s, ok := p.Type.(*ast.SelectorExpr)
		return ok && s.Sel.Name == "ClickHouseClient"
	})
}

// 查 ClickHouse 的每个方法都写进了 calls：没写进来的，没有人在真的库上跑过它
func TestEveryMethodIsCalled(t *testing.T) {
	repos, listed := constructors(nil), calls(nil, time.Now())
	want := map[string]bool{}
	for _, name := range exportedWithClient(t) {
		if !strings.HasPrefix(name, "New") {
			want[name] = true
			continue
		}
		repo, ok := repos[name]
		if !ok {
			t.Errorf("%s 没有写进 constructors", name)
			continue
		}
		for i := range repo.outward.NumMethod() {
			want[name+"."+repo.outward.Method(i).Name] = true
		}
	}
	if len(want) < 60 {
		t.Fatalf("只认出 %d 个，这条测试的认法过时了", len(want))
	}
	for name := range want {
		if len(listed[name]) == 0 {
			t.Errorf("%s 没有写进 calls：加上怎么调它", name)
		}
	}
	for name := range listed {
		if !want[name] {
			t.Errorf("calls 里的 %s 已经没有了", name)
		}
	}
}
