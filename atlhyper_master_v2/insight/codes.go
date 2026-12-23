package insight

import "AtlHyper/atlhyper_master_v2/model"

// scope
const (
	ScopeInfra = "infra"
	ScopeNode  = "node" // key = 节点名
	// ScopeResource 资源抽屉；key = kind:namespace/name（集群级对象 kind:name）
	ScopeResource = "resource"
	// ScopeServices 服务列表；ScopeService 服务详情（key = namespace/name）；ScopeMap 依赖图
	ScopeServices = "services"
	ScopeService  = "service"
	ScopeMap      = "map"
	// ScopeLogs 日志页；ScopeTraces 链路页（key = 服务名，空 = 请求最多的）
	ScopeLogs   = "logs"
	ScopeTraces = "traces"
	// ScopeIncidents 事件页
	ScopeIncidents = "incidents"
	// ScopeSLO SLO 页（默认窗口）；ScopeSLODomain SLO 页选中的一个入口（key = 域名，window 与页面相同）
	ScopeSLO       = "slo"
	ScopeSLODomain = "slo.domain"
	// ScopeTrace 链路详情（key = traceId）
	ScopeTrace = "trace"

	ScopeCapacity = "capacity"
	ScopeErrors   = "errors" // 错误页
)

// InsightCode 句子的代码（与规格里的 InsightCode 枚举一致，测试核对）
const (
	// 基础设施：粗体那句
	CodeInfraOffline     = "infra.offline"      // {offline, total}
	CodeInfraMemoryTight = "infra.memory_tight" // {total, node}
	CodeInfraDisk        = "infra.disk"         // {total, node}
	CodeInfraOK          = "infra.ok"           // {total}
	// 基础设施：补充句
	CodeInfraNodeMemory     = "infra.node_memory"      // {pct}：吃紧的那个节点内存用到多少
	CodeInfraNodeDisk       = "infra.node_disk"        // {pct}：吃紧的那个节点主磁盘用到多少
	CodeInfraPodRestarting  = "infra.pod_restarting"   // {pod, restarts}：那个节点上近期重启过的 Pod 里累计最多的（上一次重启的时刻不知道）
	CodeInfraPodRestartedAt = "infra.pod_restarted_at" // {pod, at, restarts}：同上，at 为上一次重启（容器上一次结束）的时刻
	CodeInfraUsage          = "infra.usage"            // {cpuPct, memoryPct}：集群平均
	CodeInfraHardware       = "infra.hardware"         // {node, part}：硬件要注意的第一处
	CodeInfraHardwareMore   = "infra.hardware_more"    // {count}：另外还有几个节点硬件要注意
	CodeInfraNodesNoData    = "infra.nodes_no_reading" // {count}：几个节点没有读数

	// 节点详情
	CodeNodeMemoryTight     = "node.memory_tight"     // {pct}：内存用到多少
	CodeNodePressureFrom    = "node.pressure_from"    // {pod}：压力来自哪个 Pod（内存用得最多的；没有用量读数时不出这句）
	CodeNodeDisk            = "node.disk"             // {pct}
	CodeNodeOK              = "node.ok"               // {}
	CodeNodeNoReading       = "node.no_reading"       // {}
	CodeNodeUsage           = "node.usage"            // {cpuPct, memoryPct}
	CodeNodePodRestarting   = "node.pod_restarting"   // {pod, restarts}：近期重启过的 Pod 里累计最多的（上一次重启的时刻不知道）
	CodeNodePodRestartedAt  = "node.pod_restarted_at" // {pod, at, restarts}：同上，at 为上一次重启（容器上一次结束）的时刻
	CodeNodeOthersOK        = "node.others_ok"        // {count, span}：其余在 span 秒内没重启过的 Pod 个数（不含已结束的）
	CodeNodeOthersRestarted = "node.others_restarted" // {count, span}：除点名的那个外在 span 秒内也重启过的 Pod 个数（不含已结束的）
	CodeNodeNICDropped      = "node.nic_dropped"      // {nic, count, lastAt}：网卡最近断过，现在连着（点名最近断的那块）
	CodeNodeNICDown         = "node.nic_down"         // {nic, lastAt}：网卡断开后还没连回来
	CodeNodeHardware        = "node.hardware"         // {part}
	CodeNodeHardwareOK      = "node.hardware_ok"      // {}

	// 资源抽屉：粗体那句
	CodeResourceOK                = "resource.ok"                  // {}
	CodeResourceNoJudgement       = "resource.no_judgement"        // {}：这一类还没有规则
	CodeResourcePodImagePull      = "resource.pod_image_pull"      // {container, image}
	CodeResourcePodOOM            = "resource.pod_oom"             // {container, restarts}
	CodeResourcePodOOMEarlier     = "resource.pod_oom_earlier"     // {container, at, restarts}：上一次因内存超限被终止早于 RecentTerminationWindow（at 为结束时刻）
	CodeResourcePodCrashLoop      = "resource.pod_crashloop"       // {container, restarts}
	CodeResourcePodPending        = "resource.pod_pending"         // {}
	CodeResourcePodNotReady       = "resource.pod_not_ready"       // {container}
	CodeResourcePodRestarted      = "resource.pod_restarted"       // {container, restarts}
	CodeResourceWorkloadStopped   = "resource.workload_stopped"    // {}
	CodeResourceWorkloadUpdating  = "resource.workload_updating"   // {updated, desired}
	CodeResourceWorkloadDown      = "resource.workload_down"       // {desired}
	CodeResourceWorkloadDegraded  = "resource.workload_degraded"   // {ready, desired}
	CodeResourceJobFailed         = "resource.job_failed"          // {}
	CodeResourceJobRunning        = "resource.job_running"         // {}
	CodeResourceJobSucceeded      = "resource.job_succeeded"       // {}
	CodeResourceJobPending        = "resource.job_pending"         // {}
	CodeResourceJobSlow           = "resource.job_slow"            // {elapsedSeconds, typicalSeconds}：还在跑，已经比平时慢一倍以上
	CodeResourceJobNearIncident   = "resource.job_near_incident"   // {subject, at, incidentAt, minutes}：开始的时间和进行中事件出事的时间只差几分钟
	CodeResourceCronJobOK         = "resource.cronjob_ok"          // {}
	CodeResourceCronJobLastFailed = "resource.cronjob_last_failed" // {job}
	CodeResourceCronJobSuspended  = "resource.cronjob_suspended"   // {}
	CodeResourceStatus            = "resource.status"              // {kind, state}：按清单同一套状态（state 为各类自己的代码）
	// 资源抽屉：补充句
	CodeResourceMemoryLimit = "resource.memory_limit" // {limit}：K8s 的写法，如 512Mi
	CodeResourceLastExit    = "resource.last_exit"    // {reason}：K8s 给的上次退出原因（Error / OOMKilled …）
	CodeResourceBadPod      = "resource.bad_pod"      // {pod, issue}：issue 取 IssueXxx

	// 服务列表
	CodeServicesUnhealthy = "services.unhealthy" // {total, bad, worst, status}：status 是最要紧那个的状态代码
	CodeServicesOthersOK  = "services.others_ok" // {count}
	CodeServicesOK        = "services.ok"        // {total}
	CodeServicesBusiest   = "services.busiest"   // {name}
	CodeServicesSlowest   = "services.slowest"   // {name, p95Ms}
	CodeServicesNone      = "services.none"      // {}：最近 15 分钟没有服务端的链路
	CodeServicesRoot      = "services.root"      // {name}：有进行中的事件，源头是 name（状态都正常时做标题，否则补在第一句）
	// 服务详情
	CodeServiceSlow     = "service.slow"     // {p95Ms, errorPct}
	CodeServiceAffected = "service.affected" // {}
	CodeServiceOK       = "service.ok"       // {p95Ms}
	CodeServiceUnknown  = "service.unknown"  // {p95Ms}
	CodeServiceUntraced = "service.untraced" // 没有链路数据
	// CodeServiceNoRequests 有链路数据，但这段时间没有请求
	CodeServiceNoRequests = "service.no_requests"
	// CodeServiceEnvRequired {count}：几个环境里都有数据、没说看哪个，不合在一起算
	CodeServiceEnvRequired = "service.env_required"
	CodeServiceTimeIn      = "service.time_in" // {callee, pct}：占比过半（timeInPhrase），时间主要花在调用它上
	// CodeServiceTimeInMinor {callee, pct}：下游里花时间最多的是它，但不过半（不说「主要」）
	CodeServiceTimeInMinor  = "service.time_in_minor"
	CodeServicePodsNotReady = "service.pods_not_ready" // {ready, total}
	CodeServiceSlowestOp    = "service.slowest_op"     // {operation, p95Ms}
	CodeServiceVsUsual      = "service.vs_usual"       // {times, usualMs}：引擎判出 P99 异常，现在是平时的几倍
	CodeServiceCPUTight     = "service.cpu_tight"      // {pod, pct}：CPU 顶着上限的 Pod（占比最高的那个）
	CodeServiceMemoryTight  = "service.memory_tight"   // {pod, pct}：内存顶着上限的 Pod
	CodeServiceUsageOK      = "service.usage_ok"       // {cpuPct, memoryPct}：CPU 与内存都没顶着上限（各自最高的占比）
	CodeServiceCPUOK        = "service.cpu_ok"         // {cpuPct}：只有 CPU 能判（内存没写上限或没有读数），没顶着
	CodeServiceMemoryOK     = "service.memory_ok"      // {memoryPct}：只有内存能判，没顶着
	// 依赖图
	CodeMapTrouble      = "map.trouble"       // {count, first}
	CodeMapOK           = "map.ok"            // {calls}：图上画的线（含入口到服务、服务到数据库）都正常，calls 是线的条数
	CodeMapCallsFailing = "map.calls_failing" // {count, source, target}：服务自己都正常，但有调用的线是 warn / crit（与线的色调同一个判断），先看最重的那条
	// CodeMapEntriesOverTarget {count, first}：服务自己都正常，但有入口按 SLO 目标判成 warn / crit（与入口方块的颜色同一个判断），先看最重的那个
	CodeMapEntriesOverTarget = "map.entries_over_target"
	CodeMapBusiest           = "map.busiest"   // {source, target, rps}
	CodeMapNone              = "map.none"      // {}：最近 15 分钟没有拓扑数据
	CodeMapRoot              = "map.root"      // {name}：有进行中的事件，源头是 name，从入口到它的调用已标出
	CodeMapRootPath          = "map.root_path" // {source, target, pct}：出事的那条路上时间花得最多的一段
	// 日志
	CodeLogsNone       = "logs.none"        // {}：最近 5 分钟没有日志
	CodeLogsOK         = "logs.ok"          // {total}
	CodeLogsErrors     = "logs.errors"      // {count, total}
	CodeLogsTopService = "logs.top_service" // {service, count}
	// 链路
	CodeTracesNone   = "traces.none"   // {}
	CodeTracesOK     = "traces.ok"     // {service, total, p95Ms}
	CodeTracesErrors = "traces.errors" // {service, total, errorPct}
	// 链路详情
	CodeTraceFailed  = "trace.failed"  // {service, operation}：最早出错的那一段
	CodeTraceMessage = "trace.message" // {message}：那一段的错误说明（有才出）
	CodeTraceSlowest = "trace.slowest" // {service, operation, selfMs, pct}：自身耗时最长的一段、占整条链路的百分比
	CodeTraceShape   = "trace.shape"   // {durationMs, spans, services}：整条链路多长、几段、经过几个服务
	// 事件页
	CodeIncidentsActive   = "incidents.active"    // {count, subject}：进行中几起、最早的那起的主体
	CodeIncidentsCalm     = "incidents.calm"      // {count}：没有进行中的，最近 7 天几起（都已恢复）
	CodeIncidentsCalmLost = "incidents.calm_lost" // {count, lost}：没有进行中的，最近 7 天几起，其中几起因失联关闭（不知道有没有恢复）
	// CodeIncidentsCalmRecovering {count, recovering}：没有进行中的，最近 7 天几起，风险都已回落，其中几起还在恢复观察（不说「都已恢复」）
	CodeIncidentsCalmRecovering = "incidents.calm_recovering"
	CodeIncidentsQuietWeek      = "incidents.quiet_week" // {}：最近 7 天没有事件
	CodeIncidentsMTTR           = "incidents.mttr"       // {count, mttrSeconds}：已恢复的几起、从开始到风险回落的平均秒数
	CodeIncidentsRecurring      = "incidents.recurring"  // {name, count}：30 天内出事最多的主体（≥ 2 次才提）
	CodeIncidentsClearing       = "incidents.clearing"   // {count}：进行中的里有几起风险已回落、正在确认
	CodeIncidentsMember         = "incidents.member"     // {subject, root}：进行中的这一起挂在哪一起源头下（列表里在源头那一行下面）
	// 总览简报：标题
	CodeBriefIncidentRoot   = "brief.incident_root"   // {subject, root}：源头与主体不同
	CodeBriefIncidentSignal = "brief.incident_signal" // {subject, signal}：signal 是事件主证据的信号代码
	CodeBriefIncidentPlain  = "brief.incident_plain"  // {subject}
	// CodeBriefIncidentGroup {root, impacted}：说的这一起是拓扑源头，归到它下面的受影响事件有几起（曾经归到过的都算，与列表的 linkedCount 同一份）
	CodeBriefIncidentGroup = "brief.incident_group"
	// CodeBriefIncidentCoGroup {subject, others}：说的这一起是同组代表，组里另外几起（同时出问题，不是受它影响）
	CodeBriefIncidentCoGroup = "brief.incident_cogroup"
	CodeBriefCalm            = "brief.calm"           // {entities}：AIOps 看着的实体数
	CodeBriefCalmPlain       = "brief.calm_plain"     // {}
	CodeBriefCalmAnomalies   = "brief.calm_anomalies" // {count}：没有事件，但有几个实体有异常信号（还没到开事件）
	CodeBriefCalmIngress     = "brief.calm_ingress"   // {count, total}：没有事件，但判得出的入口里有几个没达标（与 SLO 页同一份汇总）
	// 总览简报：正文
	CodeBriefIncidentMembers       = "brief.incident_members"       // {affected, total}
	CodeBriefIncidentRestarts      = "brief.incident_restarts"      // {pods, count, span}：上一次重启在近 span 秒（RecentTerminationWindow）内的成员 Pod 几个、它们累计重启几次
	CodeBriefIncidentMore          = "brief.incident_more"          // {count}：另外还有几起在进行
	CodeBriefIncidentClearing      = "brief.incident_clearing"      // {remainingSeconds}：风险已回落，再保持多少秒没回升就进入恢复观察
	CodeBriefIncidentInvestigation = "brief.incident_investigation" // {statement}：调查定的根因（大模型写的话，只给有 ai.analyze 的人）
	// CodeBriefIncidentInvestigationEarlier {statement, at}：调查定的根因，但这份结论早于这一轮的起点（at 为结论的时刻），这一轮还没有结论
	CodeBriefIncidentInvestigationEarlier = "brief.incident_investigation_earlier"
	CodeBriefIncidentsUnknown             = "brief.incidents_unknown"     // {}：读不到事件汇总，不知道有没有事件
	CodeBriefIngressStatus                = "brief.ingress_status"        // {healthy, total, span}：按目标窗口（span，各入口不同时为 mixed）判得出的入口里几个达标
	CodeBriefRecentIncidents              = "brief.recent_incidents"      // {count}：最近 7 天几起（都已恢复）
	CodeBriefRecentIncidentsLost          = "brief.recent_incidents_lost" // {count, lost}：最近 7 天几起，其中几起因失联关闭（不知道有没有恢复）
	// CodeBriefRecentIncidentsRecovering {count, recovering}：最近 7 天几起，风险都已回落，其中几起还在恢复观察
	CodeBriefRecentIncidentsRecovering = "brief.recent_incidents_recovering"
	CodeBriefQuietWeek                 = "brief.quiet_week"    // {}
	CodeBriefTightestNode              = "brief.tightest_node" // {node, pct}：内存用得最多的节点
	// 总览四个数下面那句
	CodeKPISteady = "kpi.steady" // {}
	CodeKPIUp     = "kpi.up"     // {pct}：最近 5 分钟比 1 小时平均高多少
	CodeKPIDown   = "kpi.down"   // {pct}
	// CodeKPIZeroNow {minutes}：最近 minutes 分钟降到 0（1 小时平均不是 0；不说「低 100%」）
	CodeKPIZeroNow  = "kpi.zero_now"
	CodeKPIPulledBy = "kpi.pulled_by" // {service}：P95 被哪个入口拉高
	CodeKPIRiskTop  = "kpi.risk_top"  // {name}：风险最高的实体
	CodeKPINoData   = "kpi.no_data"   // {}
	CodeKPIRiskUp   = "kpi.risk_up"   // {points}：风险分最近 5 分钟比 1 小时平均高几分
	CodeKPIRiskDown = "kpi.risk_down" // {points}
	// 建议的问题（点了等于在提问框里问这句）
	CodeAskHowToFix        = "ask.how_to_fix"
	CodeAskWhoElseAffected = "ask.who_else_affected"
	CodeAskHappenedBefore  = "ask.happened_before"
	CodeAskLast24h         = "ask.last_24h"
	CodeAskTightestNode    = "ask.tightest_node"
	CodeAskErrorBudget     = "ask.error_budget"
	// 故障链一环的证据：节的标题
	CodeEvidenceK8sEvents      = "evidence.k8s_events"
	CodeEvidenceContainers     = "evidence.containers"
	CodeEvidenceNodeConditions = "evidence.node_conditions"
	CodeEvidenceNodePods       = "evidence.node_pods"
	CodeEvidenceServiceNow     = "evidence.service_now"
	CodeEvidenceDependencyNow  = "evidence.dependency_now" // {via}：这条调用现在的请求量、错误率、P95
	CodeEvidencePodDeletion    = "evidence.pod_deletion"   // Pod：正在被删除
	// 证据：list 的条目
	CodeEvidenceEvent     = "evidence.event"      // {reason, count}：K8s 事件原因原样
	CodeEvidenceLastAt    = "evidence.last_at"    // {at}
	CodeEvidenceNoEvents  = "evidence.no_events"  // {}
	CodeEvidencePodStatus = "evidence.pod_status" // {name, status}：status 是 K8s 原样的状态
	CodeEvidenceOthersOK  = "evidence.others_ok"  // {ok, total}
	// CodeEvidencePodBeingDeleted {name}：节点上这个 Pod 正在被删除（kubectl 的 Terminating）
	CodeEvidencePodBeingDeleted = "evidence.pod_being_deleted"
	// CodeEvidencePodTerminating {at, graceSeconds, deadlineAt}：at 为发起删除的时刻，deadlineAt 为宽限期到期的时刻
	CodeEvidencePodTerminating = "evidence.pod_terminating"
	// CodeEvidencePodImage Pod：镜像与模板不一致（与变更记录的 pod_image_changed 同一条规则，按现在的快照）
	CodeEvidencePodImage = "evidence.pod_image"
	// CodeEvidencePodImageDrift {container, image, template}：这个容器现在的 spec 镜像与模板里同名容器的不一致
	CodeEvidencePodImageDrift = "evidence.pod_image_drift"
	// 证据：kv 的名称
	CodeKVMemoryLimit     = "kv.memory_limit"     // {container}
	CodeKVMemoryRequest   = "kv.memory_request"   // {container}
	CodeKVRestarts        = "kv.restarts"         // {container}
	CodeKVLastTermination = "kv.last_termination" // {container}
	// CodeKVLastTerminationEarlier {container, at}：上次被终止不在这次的时间轴里（at 为结束时刻），不是这次的原因
	CodeKVLastTerminationEarlier = "kv.last_termination_earlier"
	CodeKVCondition              = "kv.condition" // {type}：节点状况的类型原样（MemoryPressure 等）
	CodeKVRPS                    = "kv.rps"
	CodeKVErrorRate              = "kv.error_rate"
	CodeKVP95                    = "kv.p95"
	// 依赖行：被调方自己记的错误率、P95（调用方记的为主，见 callgraph）
	CodeKVCalleeErrorRate = "kv.callee_error_rate"
	CodeKVCalleeP95       = "kv.callee_p95"
	// 依赖行的说明：被调方有链路数据、这段时间一次都没记到 / 请求可能没到被调方 / 回包可能没回来 / 只有被调方的记录
	CodeEvidenceCalleeNoRecord   = "evidence.callee_no_record"
	CodeEvidenceCallNotReached   = "evidence.call_not_reached"
	CodeEvidenceCallResponseLost = "evidence.call_response_lost"
	CodeEvidenceCallBasisCallee  = "evidence.call_basis_callee"
	// 为什么说是它 / 为什么排除它
	CodeWhyRootKilled   = "why.root_killed"        // {count}：最早出问题的一环（按时间先后，不是根因结论）被终止 / 退避了几次
	CodeWhyRootFirst    = "why.root_first"         // {}：集群里最早出问题的一环（按时间先后，不是根因结论；链上的成员中，外部探测不算）
	CodeWhyPropagated   = "why.propagated"         // {delaySeconds}：比源头晚多久
	CodeWhyNodeRuledOut = "why.node_ruled_out"     // {ok}：节点没有压力、其它 Pod 都正常
	CodeWhyNoSignal     = "why.no_signal"          // {}：没有它自己的异常信号
	CodeWhyDependency   = "why.dependency"         // {via}：事件里的服务调用的下游，不是事件成员，曲线只供对照
	CodeWhyBeforeRoot   = "why.before_root"        // {leadSeconds}：比源头还早开始出问题
	CodeWhyExternalOK   = "why.external_reachable" // {count}：这段时间从外面探测一直打得开，排除外部
	CodeWhyExternalNone = "why.external_no_data"   // {}：没有这个域名的探测结果
	// CodeWhyExternalFirst 外部一环 {leadSeconds}：外部探测比集群里最早出问题的一环（源头）早这么久先发现；外部是从外面看到的症状，不是链上的一环
	CodeWhyExternalFirst = "why.external_first"
	// CodeWhyNodeNICDropped 节点的网卡这段时间断过：不能按「没有压力、Pod 都正常」排除 {}
	CodeWhyNodeNICDropped = "why.node_nic_dropped"
	// 证据补全：各环新增的节（标题、条目、kv 名称）
	CodeEvidenceQueryFailed     = "evidence.query_failed"     // {}：这一节的数没取到（查询出错）
	CodeEvidenceNoData          = "evidence.no_data"          // {}：这段时间没有数据
	CodeEvidenceAt              = "evidence.at"               // {at}
	CodeEvidenceProbeAttempts   = "evidence.probe_attempts"   // 外部：最近几次探测
	CodeEvidenceProbeWindow     = "evidence.probe_window"     // {count, failed}：故障链这段时间探测几次、几次没打开
	CodeEvidenceProbeOK         = "evidence.probe_ok"         // {status}
	CodeEvidenceProbeBadStatus  = "evidence.probe_bad_status" // {status}：收到了回应，但不算打得开
	CodeEvidenceProbeError      = "evidence.probe_error"      // {errorType}：dns / connect / tls / timeout / other
	CodeEvidenceProbeDNS        = "evidence.probe_dns"        // 外部：域名解析
	CodeEvidenceDNSOK           = "evidence.dns_ok"           // {dnsMs}
	CodeEvidenceDNSFailed       = "evidence.dns_failed"       // {count, total}
	CodeEvidenceCert            = "evidence.cert"             // 外部：证书
	CodeEvidenceCertDays        = "evidence.cert_days"        // {days, notAfterAt}
	CodeEvidenceCertRenewing    = "evidence.cert_renewing"    // {}
	CodeEvidenceCertNone        = "evidence.cert_none"        // {}
	CodeEvidenceProbePhases     = "evidence.probe_phases"     // 外部：最近一次的耗时分段
	CodeEvidenceStatusSplit     = "evidence.status_split"     // {span}：入口的响应状态分布
	CodeEvidenceErrorOperations = "evidence.error_operations" // {fromAt, toAt}：入口：出错的请求是哪个接口（服务这一层、这段时间）
	CodeEvidenceErrorOperation  = "evidence.error_operation"  // {operation, sharePct, errorPct}：只给比例
	CodeEvidenceNoErrors        = "evidence.no_errors"        // {}
	CodeEvidenceRuntimePeak     = "evidence.runtime_peak"     // 运行时：这段时间的最高值
	CodeEvidenceProfileLatest   = "evidence.profile_latest"   // 运行时：最近一次剖析（profiles.read）
	CodeEvidenceProfile         = "evidence.profile"          // {profileKind, at}；sub 是那次剖析的结论（profile.* 代码）
	CodeEvidenceProfileNone     = "evidence.profile_none"     // {}
	// CodeEvidenceIngressErrorsNotInService 入口一环 {span, errorPct, fromAt, toAt}：入口这一层这段时间有 5xx，
	// 服务自己这一层（链路）这段时间没有出错的请求：请求可能没到服务
	CodeEvidenceIngressErrorsNotInService = "evidence.ingress_errors_not_in_service"
	// CodeEvidenceProfileForIncident 服务 / 运行时一环：这起事件为它抓的剖析（抓剖析的方案；profiles.read）
	CodeEvidenceProfileForIncident = "evidence.profile_for_incident"
	// CodeEvidenceProfileStack 那次剖析停得最多的一处 {where, count}（where 是函数名）
	CodeEvidenceProfileStack = "evidence.profile_stack"

	// CodePlanReasonSlowCPULow 抓剖析方案的理由：{service, times, usualMs, cpuPct, cpuOf (limit / request), cpuMaxPct}
	CodePlanReasonSlowCPULow = "plan.reason.slow_cpu_low"
	// CodePlanReasonSlowCPULowNoUsual 同上，不知道平时的 P99：{service, cpuPct, cpuOf, cpuMaxPct}
	CodePlanReasonSlowCPULowNoUsual = "plan.reason.slow_cpu_low_no_usual"
	CodeEvidenceSlowCalls           = "evidence.slow_calls"         // 依赖：慢的调用（数据库按语句、服务按接口）
	CodeEvidenceDBCall              = "evidence.db_call"            // {operation, table, p99Ms, errorPct}
	CodeEvidenceOpCall              = "evidence.op_call"            // {operation, p99Ms, errorPct}
	CodeEvidenceLogsAtOnset         = "evidence.logs_at_onset"      // 依赖：同一时刻的日志（logs.read）
	CodeEvidenceLogLine             = "evidence.log_line"           // {body}：日志正文原样（截断）
	CodeEvidenceLogAt               = "evidence.log_at"             // {at, level}
	CodeEvidencePodMemory           = "evidence.pod_memory"         // Pod：内存够不够
	CodeEvidenceMemoryAtKill        = "evidence.memory_at_kill"     // {atKillBytes, at}
	CodeEvidenceMemoryUsage         = "evidence.memory_usage"       // {container, p95Bytes, maxBytes}
	CodeEvidenceMemorySuggest       = "evidence.memory_suggest"     // {container, toBytes}
	CodeEvidenceMemoryNoEstimate    = "evidence.memory_no_estimate" // {}
	CodeEvidenceMemoryNoSeries      = "evidence.memory_no_series"   // {}
	CodeEvidenceNIC                 = "evidence.nic"                // {node}：节点的网卡这段时间断过没有
	CodeEvidenceNICDropped          = "evidence.nic_dropped"        // {nic, count, lastAt}
	CodeEvidenceNICDown             = "evidence.nic_down"           // {nic, count, lastAt}：断开后还没连回来
	CodeEvidenceNICOK               = "evidence.nic_ok"             // {}
	CodeEvidenceNICUnknown          = "evidence.nic_unknown"        // {}：没有数据，或数据盖不住这一段
	CodeEvidenceHardware            = "evidence.hardware"           // 节点：硬件检查（条目用 node.hardware / node.hardware_ok）
	CodeKVPhaseDNS                  = "kv.phase_dns"
	CodeKVPhaseConnect              = "kv.phase_connect"
	CodeKVPhaseTLS                  = "kv.phase_tls"
	CodeKVPhaseTTFB                 = "kv.phase_ttfb"
	CodeKVPhaseTotal                = "kv.phase_total"
	CodeKVStatus                    = "kv.status" // {code}：2xx / 3xx / 4xx / 5xx
	CodeKVGoroutines                = "kv.goroutines"
	CodeKVHeap                      = "kv.heap"
	CodeKVPoolUsed                  = "kv.pool_used"
	CodeKVPoolMax                   = "kv.pool_max"
	CodeKVPoolPending               = "kv.pool_pending"
	CodeKVGCPauseP99                = "kv.gc_pause_p99"
	// 调查里对这个实体的结论（statement / basis 是大模型写的话，原样给；只给有 ai.analyze 的人）
	CodeWhyInvestigationRoot      = "why.investigation_root"      // {statement, pct}：调查认为根因就是它（pct 调查的把握）
	CodeWhyInvestigationConfirmed = "why.investigation_confirmed" // {statement, basis, pct}：调查认为成立的判断
	CodeWhyInvestigationRuledOut  = "why.investigation_ruled_out" // {statement, basis, pct}：调查认为可以排除它
	CodeWhyInvestigationOpen      = "why.investigation_open"      // {statement, basis, pct}：调查还不确定

	// 故障链底部「这段时间的变更和作业」的结论
	CodeChangesNoneInWindow      = "changes.none_in_window"      // {}：这段时间里没有变更
	CodeChangesDeployBeforeOnset = "changes.deploy_before_onset" // {namespace, name, at, minutes}：源头开始前不久同命名空间有发布
	CodeChangesNoDeploy24h       = "changes.no_deploy_24h"       // {}：开始前 24 小时没有发布
	CodeChangesRecordingGap      = "changes.recording_gap"       // {at}：这段时间里 AtlHyper 重启过，变更记录可能有缺口
	CodeChangesOwnerUnrecorded   = "changes.owner_unrecorded"    // {pod, kind, namespace, name}：Pod 的属主是 AtlHyper 不记录变更的对象（自定义资源等）
	// 入口事件的变更为什么有关（ChangeItem.related）：路径上的组件
	CodeChangesRelatedEntryDeclared        = "changes.related_entry_declared"         // {}：入口路径上的共用组件（集群设置里声明的）
	CodeChangesRelatedEntryDeclaredNote    = "changes.related_entry_declared_note"    // {note}：同上，带声明时写的说明
	CodeChangesRelatedEntryGateway         = "changes.related_entry_gateway"          // {namespace, name}：这个入口挂的网关
	CodeChangesRelatedEntryGatewayWorkload = "changes.related_entry_gateway_workload" // {namespace, name}：这个入口挂的网关背后的工作负载
	CodeChangesRelatedEntryRoute           = "changes.related_entry_route"            // {kind, namespace, name}：这个入口的路由对象
	// SLO 页
	CodeSLONone         = "slo.none"          // {}：还没有入口
	CodeSLOOK           = "slo.ok"            // {total, span}：目标窗口里有请求的入口都达标（span 是目标窗口，各入口不同时为 mixed）
	CodeSLONoTraffic    = "slo.no_traffic"    // {total, span}：所有读到的入口在目标窗口里都没有请求
	CodeSLOQuietDomains = "slo.quiet_domains" // {count, span}：另有几个入口在目标窗口里没有请求
	CodeSLONotCollected = "slo.not_collected" // {count}：几个入口这一轮没读到目标窗口的数据，判断不了达没达标
	CodeSLOBreaching    = "slo.breaching"     // {count, total, host, span}：没达标几个、最差的入口
	CodeSLOAtRisk       = "slo.at_risk"       // {count, total, host, span}：告警几个、最差的入口
	CodeSLOTightest     = "slo.tightest"      // {host, pct}：错误预算剩得最少的入口
	CodeSLOSlowest      = "slo.slowest"       // {host, p95Ms}：P95 最慢的入口
	CodeSLOExhaust      = "slo.exhaust"       // {host, exhaustSeconds}：按现在的速度最先用完错误预算的入口与多久
	CodeSLOCertExpiring = "slo.cert_expiring" // {host, daysLeft, count}：证书快到期的入口个数与最早到期的那个
	// CodeSLOBudgetExhausted {host, count}：错误预算剩得最少的入口已经用完（剩余 ≤ 0），与用完的一共几个；此时不说 slo.tightest
	CodeSLOBudgetExhausted = "slo.budget_exhausted"

	// SLO 的一个入口
	// 入口的句子都按它的目标窗口（span，秒），与页面的查看窗口无关
	CodeSLODomainNone         = "slo.domain_none"          // {span}：目标窗口里没有请求
	CodeSLODomainNotCollected = "slo.domain_not_collected" // {span}：这一轮没读到目标窗口的数据
	CodeSLODomainOK           = "slo.domain_ok"            // {availability, target, p95Ms, targetMs, span}：两项都在目标内
	CodeSLODomainBelow        = "slo.domain_below"         // {availability, target, span}：可用性低于目标
	CodeSLODomainSlow         = "slo.domain_slow"          // {p95Ms, targetMs, span}：P95 超过目标
	CodeSLODomainBurning      = "slo.domain_burning"       // {}：两项都在目标内，但错误预算烧得快
	CodeSLODomainBudgetLeft   = "slo.domain_budget_left"   // {pct}：错误预算还剩多少
	// CodeSLODomainBudgetExhausted {}：错误预算已经用完（剩余 ≤ 0，超支时是负数）；此时不说还剩多少
	CodeSLODomainBudgetExhausted = "slo.domain_budget_exhausted"
	CodeSLODomainExhaust         = "slo.domain_exhaust"     // {pct, exhaustSeconds}：还剩多少、按现在的速度多久用完
	CodeSLODomainLowTraffic      = "slo.domain_low_traffic" // {total, bad, span}：目标窗口里请求太少，百分比容易失真
	CodeSLODomainErrorsFrom      = "slo.domain_errors_from" // {service, pct}：目标窗口里出错的请求大半来自一个后端服务（有两个以上后端时）
)

// 容量页（scope capacity）
const (
	CodeCapacityNone           = "capacity.none"            // {}：还没算过或没有可预测的对象
	CodeCapacityNothingSoon    = "capacity.nothing_soon"    // {}：照现在的涨法没有会用完的
	CodeCapacityFirstVolume    = "capacity.first_volume"    // {namespace, name, pct, days}：最先用完的是这个存储卷
	CodeCapacityFirstNode      = "capacity.first_node"      // {name, pct, days}：最先用完的是这个节点的内存
	CodeCapacityFirstPods      = "capacity.first_pods"      // {pct, days}：最先用完的是集群可分配的内存（按申请量）
	CodeCapacityFirstDisk      = "capacity.first_disk"      // {name, mount, pct, days}：最先用完的是这个节点的系统盘
	CodeCapacityFullVolume     = "capacity.full_volume"     // {namespace, name}：这个存储卷已经满了
	CodeCapacityFullNode       = "capacity.full_node"       // {name}：这个节点的内存已经满了
	CodeCapacityFullPods       = "capacity.full_pods"       // {}：集群可分配的内存已经被申请满了
	CodeCapacityFullDisk       = "capacity.full_disk"       // {name, mount}：这个节点的系统盘已经用到满线
	CodeCapacityOverRequested  = "capacity.over_requested"  // {services, memBytes}：几个服务申请的内存比实际用的多出一倍以上、合计多占多少
	CodeCapacityUnderRequested = "capacity.under_requested" // {count}：几个工作负载申请不够或顶着上限
)

// 错误页（S4）
const (
	CodeErrorsNone   = "errors.none"   // {}：这段时间没有出错
	CodeErrorsSome   = "errors.some"   // {kinds, occurrences}：几种、共几次
	CodeErrorsFresh  = "errors.fresh"  // {n}：几种是新出现的
	CodeErrorsBack   = "errors.back"   // {n, quietHours}：几种是停了一阵又出现的
	CodeErrorsRising = "errors.rising" // {n, factor, days}：几种比过去几天同一时段多了几倍以上
	CodeErrorsCalm   = "errors.calm"   // {}：都是老问题，次数和平时差不多
	CodeErrorsTop    = "errors.top"    // {service, pct}：出现最多的服务占多少
	CodeErrorsClient = "errors.client" // {kinds, occurrences}：其中几种是调用方的问题（4xx、被退回），不算服务出错
)

// 资源抽屉里 Pod 的问题（bad_pod 的 issue 参数）
const (
	IssueImagePull = "image_pull"
	IssueOOM       = "oom"
	IssueCrashLoop = "crashloop"
	IssuePending   = "pending"
	IssueNotReady  = "not_ready"
	IssueRestarted = "restarted"
	// IssueOOMEarlier 上一次因内存超限被终止已超过 RecentTerminationWindow、现在正常（与 IssueRestarted 一样不算有问题的 Pod）
	IssueOOMEarlier = "oom_earlier"
)

// 按钮
const (
	ActionViewNode     = "view_node"
	ActionViewCapacity = "view_capacity"
	ActionViewPod      = "view_pod"      // target.ref = namespace/name
	ActionViewMap      = "view_map"      // 依赖图
	ActionViewService  = "view_service"  // target.ref = namespace/name
	ActionViewIncident = "view_incident" // target.ref = 事件编号
	ActionViewSLO      = "view_slo"      // target.ref = 入口域名
	ActionViewError    = "view_error"    // target.ref = 错误的指纹
	ActionViewAICall   = "view_ai_call"  // target.ref = 服务/traceId/spanId（AI 应用的一次调用）
)

// 运行时页签（S2）与 AI 应用（S5）：结论随各自的接口给（ServiceRuntime.insight、GenAIUses.insight）
const (
	ScopeRuntime = "service.runtime"
	ScopeAIApps  = "aiapps"

	CodeRuntimePoolSaturated  = "runtime.pool_saturated"  // {pool, pending}
	CodeRuntimeSaturatedSince = "runtime.saturated_since" // {at}
	CodeRuntimePoolBusy       = "runtime.pool_busy"       // {pool, used, max}
	CodeRuntimeOK             = "runtime.ok"              // {}
	CodeRuntimeGoroutines     = "runtime.goroutines"      // {count}：协程（线程）大约几个
	CodeRuntimePoolsOK        = "runtime.pools_ok"        // {}
	CodeRuntimePoolsNone      = "runtime.pools_none"      // {}

	CodeAIAppsNone            = "aiapps.none"             // {}
	CodeAIAppsNotInstrumented = "aiapps.not_instrumented" // {}：最近 7 天集群里没有服务上报大模型段
	CodeAIAppsTotal           = "aiapps.total"            // {calls, tokens, service, useKey, heavyTokens}
	CodeAIAppsErrors          = "aiapps.errors"           // {count, reasonCode}
	CodeAIAppsOK              = "aiapps.ok"               // {}
	CodeAIAppsTruncated       = "aiapps.truncated"        // {calls}
)

// 事件页第一屏：影响与到现在知道的（故障链的 brief）
const (
	CodeIncidentImpactRequests   = "incident.impact_requests"     // {count, pct}：出问题期间失败了几个请求、占多少
	CodeIncidentImpactRequestsAt = "incident.impact_requests_at"  // {name, count, pct}：同上，是哪一个服务或入口
	CodeIncidentImpactLatency    = "incident.impact_latency"      // {toMs, fromMs}：P95 最高多少、之前多少
	CodeIncidentImpactProbe      = "incident.impact_probe"        // {host, count}：从外面打开失败了几次
	CodeIncidentKnownErrorRate   = "incident.known_error_rate"    // {fromPct, toPct, at}：错误率从多少升到多少、几点开始
	CodeIncidentKnownErrorRateAt = "incident.known_error_rate_at" // {toPct, at}：不知道之前多少
	CodeIncidentKnownLatency     = "incident.known_latency"       // {fromMs, toMs, at}
	CodeIncidentKnownLatencyAt   = "incident.known_latency_at"    // {toMs, at}
	CodeIncidentKnownDeploy      = "incident.known_deploy"        // {name, to, at}：开始前不久发布过哪一版
	CodeIncidentKnownDeployPlain = "incident.known_deploy_plain"  // {name, at}：同上，不是换镜像或镜像没有标签
)

// AllCodes 全部句子代码（核对规格用）
func AllCodes() []string {
	return []string{
		CodeIncidentImpactRequests, CodeIncidentImpactRequestsAt, CodeIncidentImpactLatency, CodeIncidentImpactProbe,
		CodeIncidentKnownErrorRate, CodeIncidentKnownErrorRateAt, CodeIncidentKnownLatency, CodeIncidentKnownLatencyAt, CodeIncidentKnownDeploy, CodeIncidentKnownDeployPlain,
		CodeInfraOffline, CodeInfraMemoryTight, CodeInfraDisk, CodeInfraOK,
		CodeInfraNodeMemory, CodeInfraNodeDisk, CodeInfraPodRestarting, CodeInfraPodRestartedAt, CodeInfraUsage,
		CodeInfraHardware, CodeInfraHardwareMore, CodeInfraNodesNoData,
		CodeNodeMemoryTight, CodeNodePressureFrom, CodeNodeDisk, CodeNodeOK, CodeNodeNoReading, CodeNodeUsage,
		CodeNodePodRestarting, CodeNodePodRestartedAt, CodeNodeOthersRestarted, CodeNodeOthersOK, CodeNodeNICDropped, CodeNodeNICDown, CodeNodeHardware, CodeNodeHardwareOK,
		CodeResourceOK, CodeResourceNoJudgement, CodeResourcePodImagePull, CodeResourcePodOOM, CodeResourcePodOOMEarlier, CodeResourcePodCrashLoop,
		CodeResourcePodPending, CodeResourcePodNotReady, CodeResourcePodRestarted, CodeResourceWorkloadStopped,
		CodeResourceWorkloadUpdating, CodeResourceWorkloadDown, CodeResourceWorkloadDegraded, CodeResourceJobFailed,
		CodeResourceJobRunning, CodeResourceJobSucceeded, CodeResourceJobPending,
		CodeResourceJobSlow, CodeResourceJobNearIncident, CodeResourceCronJobOK, CodeResourceCronJobLastFailed, CodeResourceCronJobSuspended, CodeResourceStatus, CodeResourceMemoryLimit,
		CodeResourceLastExit, CodeResourceBadPod,
		CodeServicesUnhealthy, CodeServicesOthersOK, CodeServicesOK, CodeServicesBusiest, CodeServicesSlowest,
		CodeServiceSlow, CodeServiceAffected, CodeServiceOK, CodeServiceUnknown, CodeServiceUntraced, CodeServiceNoRequests, CodeServiceEnvRequired, CodeServiceTimeIn, CodeServiceTimeInMinor, CodeServicePodsNotReady, CodeServiceSlowestOp,
		CodeServiceVsUsual, CodeServiceCPUTight, CodeServiceMemoryTight, CodeServiceUsageOK, CodeServiceCPUOK, CodeServiceMemoryOK,
		CodeMapTrouble, CodeMapOK, CodeMapCallsFailing, CodeMapEntriesOverTarget, CodeMapBusiest, CodeServicesNone, CodeMapNone, CodeServicesRoot, CodeMapRoot, CodeMapRootPath,
		CodeLogsNone, CodeLogsOK, CodeLogsErrors, CodeLogsTopService, CodeTracesNone, CodeTracesOK, CodeTracesErrors,
		CodeTraceFailed, CodeTraceMessage, CodeTraceSlowest, CodeTraceShape,
		CodeIncidentsActive, CodeIncidentsCalm, CodeIncidentsCalmLost, CodeIncidentsCalmRecovering, CodeIncidentsQuietWeek, CodeIncidentsMTTR, CodeIncidentsRecurring, CodeIncidentsClearing, CodeIncidentsMember,
		CodeBriefIncidentRoot, CodeBriefIncidentSignal, CodeBriefIncidentPlain, CodeBriefIncidentGroup, CodeBriefIncidentCoGroup, CodeBriefCalm, CodeBriefCalmPlain, CodeBriefCalmAnomalies, CodeBriefCalmIngress,
		CodeBriefIncidentMembers, CodeBriefIncidentRestarts, CodeBriefIncidentMore, CodeBriefIncidentClearing, CodeBriefIngressStatus,
		CodeBriefIncidentInvestigation, CodeBriefIncidentInvestigationEarlier, CodeBriefIncidentsUnknown, CodeBriefIncidentRootCause, CodeBriefIncidentDirectCause, CodeBriefIncidentCauseLikely, CodeBriefIncidentCauseGap, CodeBriefIncidentCauseEarlier,
		CodeBriefRecentIncidents, CodeBriefRecentIncidentsLost, CodeBriefRecentIncidentsRecovering, CodeBriefQuietWeek, CodeBriefTightestNode,
		CodeKPISteady, CodeKPIUp, CodeKPIDown, CodeKPIZeroNow, CodeKPIPulledBy, CodeKPIRiskTop, CodeKPINoData, CodeKPIRiskUp, CodeKPIRiskDown,
		CodeAskHowToFix, CodeAskWhoElseAffected, CodeAskHappenedBefore, CodeAskLast24h, CodeAskTightestNode, CodeAskErrorBudget,
		CodeEvidenceK8sEvents, CodeEvidenceContainers, CodeEvidenceNodeConditions, CodeEvidenceNodePods, CodeEvidenceServiceNow,
		CodeEvidenceEvent, CodeEvidenceLastAt, CodeEvidenceNoEvents, CodeEvidencePodStatus, CodeEvidenceOthersOK,
		CodeEvidencePodDeletion, CodeEvidencePodTerminating, CodeEvidencePodBeingDeleted, CodeEvidencePodImage, CodeEvidencePodImageDrift,
		CodeKVMemoryLimit, CodeKVMemoryRequest, CodeKVRestarts, CodeKVLastTermination, CodeKVLastTerminationEarlier, CodeKVCondition, CodeKVRPS, CodeKVErrorRate, CodeKVP95,
		CodeWhyRootKilled, CodeWhyRootFirst, CodeWhyPropagated, CodeWhyNodeRuledOut, CodeWhyNodeNICDropped, CodeWhyNoSignal,
		CodeWhyInvestigationRoot, CodeWhyInvestigationDirect, CodeWhyInvestigationConfirmed, CodeWhyInvestigationRuledOut, CodeWhyInvestigationOpen, CodeWhyDependency,
		CodeWhyBeforeRoot, CodeWhyExternalOK, CodeWhyExternalNone, CodeWhyExternalFirst,
		CodeEvidenceQueryFailed, CodeEvidenceNoData, CodeEvidenceAt,
		CodeEvidenceProbeAttempts, CodeEvidenceProbeWindow, CodeEvidenceProbeOK, CodeEvidenceProbeBadStatus, CodeEvidenceProbeError,
		CodeEvidenceProbeDNS, CodeEvidenceDNSOK, CodeEvidenceDNSFailed, CodeEvidenceCert, CodeEvidenceCertDays, CodeEvidenceCertRenewing,
		CodeEvidenceCertNone, CodeEvidenceProbePhases, CodeEvidenceStatusSplit, CodeEvidenceErrorOperations, CodeEvidenceErrorOperation,
		CodeEvidenceNoErrors, CodeEvidenceIngressErrorsNotInService, CodeEvidenceRuntimePeak, CodeEvidenceProfileLatest, CodeEvidenceProfile, CodeEvidenceProfileNone,
		CodeEvidenceProfileForIncident, CodeEvidenceProfileStack, CodePlanReasonSlowCPULow, CodePlanReasonSlowCPULowNoUsual,
		CodeEvidenceSlowCalls, CodeEvidenceDBCall, CodeEvidenceOpCall, CodeEvidenceLogsAtOnset, CodeEvidenceLogLine, CodeEvidenceLogAt,
		CodeEvidencePodMemory, CodeEvidenceMemoryAtKill, CodeEvidenceMemoryUsage, CodeEvidenceMemorySuggest, CodeEvidenceMemoryNoEstimate,
		CodeEvidenceMemoryNoSeries, CodeEvidenceHardware,
		CodeEvidenceNIC, CodeEvidenceNICDropped, CodeEvidenceNICDown, CodeEvidenceNICOK, CodeEvidenceNICUnknown,
		CodeKVPhaseDNS, CodeKVPhaseConnect, CodeKVPhaseTLS, CodeKVPhaseTTFB, CodeKVPhaseTotal, CodeKVStatus,
		CodeKVGoroutines, CodeKVHeap, CodeKVPoolUsed, CodeKVPoolMax, CodeKVPoolPending, CodeKVGCPauseP99,
		// 证据里剖析那一条的结论与剖析页同一套代码
		model.ProfileNoteBlockedOnDB, model.ProfileNoteBlockedMost, model.ProfileNoteTopOwn, model.ProfileNoteTopLib,
		CodeEvidenceDependencyNow, CodeKVCalleeErrorRate, CodeKVCalleeP95,
		CodeEvidenceCalleeNoRecord, CodeEvidenceCallNotReached, CodeEvidenceCallResponseLost, CodeEvidenceCallBasisCallee,
		CodeChangesNoneInWindow, CodeChangesDeployBeforeOnset, CodeChangesNoDeploy24h, CodeChangesRecordingGap, CodeChangesOwnerUnrecorded,
		CodeChangesRelatedEntryDeclared, CodeChangesRelatedEntryDeclaredNote, CodeChangesRelatedEntryGateway,
		CodeChangesRelatedEntryGatewayWorkload, CodeChangesRelatedEntryRoute,
		CodeSLONone, CodeSLOOK, CodeSLONoTraffic, CodeSLOQuietDomains, CodeSLONotCollected, CodeSLOBreaching, CodeSLOAtRisk, CodeSLOTightest, CodeSLOSlowest,
		CodeSLOExhaust, CodeSLOCertExpiring, CodeSLOBudgetExhausted,
		CodeSLODomainNone, CodeSLODomainNotCollected, CodeSLODomainOK, CodeSLODomainBelow, CodeSLODomainSlow, CodeSLODomainBurning,
		CodeSLODomainBudgetLeft, CodeSLODomainBudgetExhausted, CodeSLODomainExhaust, CodeSLODomainLowTraffic, CodeSLODomainErrorsFrom,
		CodeCapacityNone, CodeCapacityNothingSoon, CodeCapacityFirstVolume, CodeCapacityFirstNode, CodeCapacityFirstPods,
		CodeCapacityFullVolume, CodeCapacityFullNode, CodeCapacityFullPods, CodeCapacityOverRequested, CodeCapacityUnderRequested,
		CodeCapacityFirstDisk, CodeCapacityFullDisk,
		CodeErrorsNone, CodeErrorsSome, CodeErrorsFresh, CodeErrorsBack, CodeErrorsRising, CodeErrorsCalm, CodeErrorsTop, CodeErrorsClient,
		CodeRuntimePoolSaturated, CodeRuntimeSaturatedSince, CodeRuntimePoolBusy, CodeRuntimeOK, CodeRuntimeGoroutines,
		CodeRuntimePoolsOK, CodeRuntimePoolsNone,
		CodeAIAppsNone, CodeAIAppsNotInstrumented, CodeAIAppsTotal, CodeAIAppsErrors, CodeAIAppsOK, CodeAIAppsTruncated,
	}
}
