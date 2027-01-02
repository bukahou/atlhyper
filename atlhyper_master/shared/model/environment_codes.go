package model

// 环境体检里的各样东西（EnvironmentItem.Key / EnvironmentRow.Key），名字在页面
const (
	EnvironmentIngress      = "ingress_requests"
	EnvironmentIngressOther = "ingress_requests_other" // 几种入口同时在用时，前一条说了一种，后面的那几种
	// EnvironmentIngressBackends 认不出是哪个服务的后端；EnvironmentIngressCoarse 耗时只分很少几档
	EnvironmentIngressBackends = "ingress_backends"
	EnvironmentIngressCoarse   = "ingress_coarse"
	EnvironmentLogs            = "logs"
	EnvironmentTraces          = "traces"
	EnvironmentContainerUsage  = "container_usage"
	EnvironmentVolumes         = "volumes"
	EnvironmentNodeMetrics     = "node_metrics"
	EnvironmentProbes          = "probes"
	EnvironmentDrops           = "packet_drops"
	EnvironmentMachines        = "machines"
	EnvironmentStore           = "store"
	EnvironmentStation         = "station"
	EnvironmentK8s             = "k8s"
	EnvironmentTelemetry       = "telemetry"
	EnvironmentTemperature     = "temperature"
	EnvironmentEtcd            = "etcd"
	EnvironmentMesh            = "mesh"
	EnvironmentWindowsNodes    = "windows_nodes"
	EnvironmentVirtualNodes    = "virtual_nodes"
	EnvironmentIngressRetired  = "ingress_nginx_retired"
	EnvironmentInsideBlocked   = "inside_blocked"
	EnvironmentSampled         = "sampled"
	EnvironmentSampledRaw      = "sampled_raw"
	EnvironmentLogsTwice       = "logs_twice"
	EnvironmentNoPodInfo       = "no_pod_info"
	EnvironmentAppsStranded    = "apps_stranded"
)

// EnvironmentKeys 全部（核对规格用；页面的名字表按规格生成的类型写全）
func EnvironmentKeys() []string {
	return []string{EnvironmentIngress, EnvironmentIngressOther, EnvironmentIngressBackends, EnvironmentIngressCoarse, EnvironmentLogs, EnvironmentTraces, EnvironmentContainerUsage, EnvironmentVolumes,
		EnvironmentNodeMetrics, EnvironmentProbes, EnvironmentDrops, EnvironmentMachines, EnvironmentStore, EnvironmentStation, EnvironmentK8s, EnvironmentTelemetry,
		EnvironmentTemperature, EnvironmentEtcd, EnvironmentMesh, EnvironmentWindowsNodes, EnvironmentVirtualNodes, EnvironmentIngressRetired,
		EnvironmentInsideBlocked, EnvironmentSampled, EnvironmentSampledRaw, EnvironmentLogsTwice, EnvironmentNoPodInfo, EnvironmentAppsStranded}
}

// 环境体检说的话；{} 里是参数。句子模板在页面
const (
	EnvSummaryOK        = "environment.summary.ok"        // {}
	EnvSummaryAttention = "environment.summary.attention" // {attention}
	EnvSummaryTodo      = "environment.summary.todo"      // {todo}
	EnvSummaryBoth      = "environment.summary.both"      // {todo, attention}
	EnvSummaryUnknown   = "environment.summary.unknown"   // {}：刚装好，第一批数据还没到
	EnvSummaryOffline   = "environment.summary.offline"   // {at}：Station 不在了，说的是断之前的样子
	EnvSummaryWaiting   = "environment.summary.waiting"   // {}：还没有收到过这个集群的数据

	EnvTagVersion        = "environment.tag.version"         // {version, distribution}；distribution 认不出为空串
	EnvTagNodes          = "environment.tag.nodes"           // {count}
	EnvTagIngress        = "environment.tag.ingress"         // {kinds}
	EnvTagIngressUnknown = "environment.tag.ingress_unknown" // {}：装着入口，认不出是哪一种
	EnvTagNoIngress      = "environment.tag.no_ingress"      // {}
	EnvTagMesh           = "environment.tag.mesh"            // {kinds}
	EnvTagMeshUnknown    = "environment.tag.mesh_unknown"    // {}：有网格的标准接口，认不出是哪一种
	EnvTagNoMesh         = "environment.tag.no_mesh"         // {}
	EnvTagNetwork        = "environment.tag.network"         // {kind}
	EnvTagApps           = "environment.tag.apps"            // {count}：最近七天里见过的
	EnvTagNoApps         = "environment.tag.no_apps"         // {}
	EnvTagArgoCD         = "environment.tag.argocd"          // {}

	// 右边的小标签
	EnvStateMissing   = "environment.state.missing"    // 没收到
	EnvStateOff       = "environment.state.off"        // 没有开
	EnvStateNotYet    = "environment.state.not_yet"    // 还采不到
	EnvStatePartly    = "environment.state.partly"     // {got, total}
	EnvStateLook      = "environment.state.look"       // 要你看一眼
	EnvStateHarmless  = "environment.state.harmless"   // 不影响监控
	EnvStateSampled   = "environment.state.sampled"    // {percent}
	EnvStateTwice     = "environment.state.twice"      // 收了两遍
	EnvStateFull      = "environment.state.full"       // {days}
	EnvStateStopped   = "environment.state.stopped"    // 断了
	EnvStateNotReadIt = "environment.state.unreadable" // 没有读到
	EnvStateEstimated = "environment.state.estimated"  // P95 是估的

	EnvIngressOff           = "environment.ingress.off"            // {kinds}：我们这边没有抓
	EnvIngressNoMetrics     = "environment.ingress.no_metrics"     // {kinds}：它自己没有开指标
	EnvIngressBlocked       = "environment.ingress.blocked"        // {kinds}：找到了指标端口，连不上
	EnvIngressNoPods        = "environment.ingress.no_pods"        // {kinds}：装着，没有找到它的 Pod
	EnvIngressWaiting       = "environment.ingress.waiting"        // {kinds}：刚打开，还没有抓过
	EnvIngressQuiet         = "environment.ingress.quiet"          // {kinds}：连上了，还没有请求经过
	EnvIngressScrapesUnread = "environment.ingress.scrapes_unread" // {}：没有查到抓得怎么样
	EnvIngressBackendsWhy   = "environment.ingress.backends"       // {names, count}：对不上集群里的任何一个服务
	EnvIngressCoarseWhy     = "environment.ingress.coarse"         // {}：耗时只分很少几档
	EnvIngressCiliumOnly    = "environment.ingress.cilium_class"   // {}：Cilium 自己的 Ingress，只认 Gateway API
	EnvIngressNotYet        = "environment.ingress.not_yet"        // {kinds}
	EnvIngressUnknownKind   = "environment.ingress.unknown_kind"   // {controllers}
	EnvIngressMixed         = "environment.ingress.mixed"          // {kinds, controllers}
	EnvIngressNone          = "environment.ingress.none"           // {}
	EnvIngressUnread        = "environment.ingress.unread"         // {}
	EnvIngressOK            = "environment.ingress.ok"             // {backends, kinds}
	EnvIngressOKPlain       = "environment.ingress.ok_plain"       // {backends}：到了，说不出从哪一种来
	EnvIngressMissing       = "environment.ingress.missing"        // {}：缺了影响什么

	EnvLogsIdle        = "environment.logs.idle"          // {at}：应用自己发，最近没有新的
	EnvLogsOff         = "environment.logs.off"           // {}
	EnvLogsQuiet       = "environment.logs.quiet"         // {namespaces}：设了，最近没有收到
	EnvLogsNoSuch      = "environment.logs.no_such"       // {namespaces}：设的命名空间不存在
	EnvLogsUnread      = "environment.logs.unread"        // {}
	EnvLogsContainers  = "environment.logs.containers"    // {namespaces}
	EnvLogsApps        = "environment.logs.apps"          // {count}
	EnvLogsBoth        = "environment.logs.both"          // {namespaces, count}
	EnvLogsMissing     = "environment.logs.missing"       // {}
	EnvLogsTwiceWhy    = "environment.logs.twice"         // {workloads, count}
	EnvTracesNone      = "environment.traces.none"        // {}
	EnvTracesOK        = "environment.traces.ok"          // {count, known}：最近 15 分钟几个；七天里见过几个
	EnvTracesQuiet     = "environment.traces.quiet"       // {count}：最近没有请求
	EnvTracesMissing   = "environment.traces.missing"     // {}
	EnvSampledWhy      = "environment.sampled.scaled"     // {services, count}
	EnvSampledRawWhy   = "environment.sampled.raw"        // {services, count}
	EnvNoPodInfoWhy    = "environment.no_pod_info.why"    // {services, count}
	EnvAppsStrandedWhy = "environment.apps_stranded.why"  // {nodes, count}
	EnvUsageNoServer   = "environment.usage.no_server"    // {}：没装 metrics-server
	EnvUsageEmpty      = "environment.usage.empty"        // {}：装着，但没有给出数
	EnvUsageUnread     = "environment.usage.unread"       // {}
	EnvUsageOK         = "environment.usage.ok"           // {got, total}
	EnvUsageMissing    = "environment.usage.missing"      // {}
	EnvVolumesOK       = "environment.volumes.ok"         // {count}
	EnvVolumesSome     = "environment.volumes.some"       // {got, total}
	EnvVolumesHost     = "environment.volumes.host"       // {count}：机器上的目录，K8s 不报
	EnvVolumesDisk     = "environment.volumes.whole_disk" // {count}：K8s 报的是它们所在的整块盘的用量
	EnvVolumesMachine  = "environment.volumes.on_machine" // {count}：上面两种都有
	EnvVolumesMixed    = "environment.volumes.mixed"      // {got, total, machine}：一部分报自己的用量，machine 个要看机器的盘
	EnvMachinesOK      = "environment.machines.ok"        // {count, logs, docker}：几台、收着日志的几台、看得到 Docker 的几台
	EnvMachinesWaiting = "environment.machines.waiting"   // {count, waiting, logs, docker}
	EnvMachinesUnread  = "environment.machines.unread"    // {count, unread, names}：选了要收、却读不了的
	EnvMachinesDropped = "environment.machines.dropped"   // {count, dropped, names}：日志写得太多、没存全的
	EnvMachinesSilent  = "environment.machines.silent"    // {count, silent, names}
	EnvNodesOK         = "environment.nodes.ok"           // {got, total}
	EnvNodesPartly     = "environment.nodes.partly"       // {nodes, count}
	EnvNodesNone       = "environment.nodes.none"         // {}
	EnvNodesMissing    = "environment.nodes.missing"      // {}
	EnvWindowsWhy      = "environment.windows.why"        // {nodes, count}
	EnvVirtualWhy      = "environment.virtual.why"        // {nodes, count}
	EnvTemperatureWhy  = "environment.temperature.why"    // {}：一台都没有给出
	EnvTemperatureFew  = "environment.temperature.some"   // {nodes, count}

	EnvProbesOK       = "environment.probes.ok"        // {count}
	EnvProbesNone     = "environment.probes.none"      // {}：没有对外的域名
	EnvProbesNoExport = "environment.probes.no_export" // {}：Station 没有配发往哪里
	EnvProbesUnread   = "environment.probes.unread"    // {}
	EnvInsideWhy      = "environment.inside.why"       // {count}

	EnvDropsOK         = "environment.drops.ok"          // {}
	EnvDropsOff        = "environment.drops.off"         // {}
	EnvDropsNothing    = "environment.drops.nothing"     // {}：开着，没有抓到
	EnvDropsMissing    = "environment.drops.missing"     // {}
	EnvDropsOther      = "environment.drops.other"       // {network}
	EnvDropsUnknown    = "environment.drops.unknown"     // {}：没有认出网络插件
	EnvDropsUnread     = "environment.drops.unread"      // {}：没有读到用的是哪种网络
	EnvDropsNotQueried = "environment.drops.not_queried" // {}：这一次没查到丢包的数

	EnvStoreOK     = "environment.store.ok"     // {used, days}：用了多少（字节）、照现在的速度够几天
	EnvStoreSteady = "environment.store.steady" // {used}：写进来的和到期删掉的差不多
	EnvStoreNew    = "environment.store.new"    // {used}：还没写满一天，算不出够几天
	EnvStoreFull   = "environment.store.full"   // {used, free, days, keep}：等不到开始删旧的就满了
	EnvStoreUnread = "environment.store.unread" // {}

	EnvStationOK      = "environment.station.ok"            // {}：Station 与 Agent 都在跑
	EnvStationAlone   = "environment.station.alone"         // {}：Station 在跑（没有每台机器上的 Agent 那一层）
	EnvStationOld     = "environment.station.old"           // {}：旧版，不带这些
	EnvK8sOK          = "environment.k8s.ok"                // {seconds}
	EnvK8sUnread      = "environment.k8s.unread"            // {kinds}
	EnvStarting       = "environment.starting"              // {}：刚装好，第一批还没到
	EnvTelemetryNone  = "environment.telemetry.none"        // {}：没有装收数据的那一层
	EnvTelemetryDown  = "environment.telemetry.down"        // {at}：从这一刻起没有新的
	EnvTelemetryStore = "environment.telemetry.unavailable" // {}：存数据的库查不了
	EnvTelemetryGone  = "environment.telemetry.after"       // {}：监控数据断着，说不出这一样
	EnvEtcdDatastore  = "environment.etcd.datastore"        // {}
	EnvMeshWhy        = "environment.mesh.why"              // {kinds}
	EnvMeshUnknown    = "environment.mesh.unknown"          // {}
	EnvRetiredWhy     = "environment.retired.why"           // {}

	// 设置 · 集群里的一格
	EnvRowOK        = "environment.row.ok"        // {}
	EnvRowAttention = "environment.row.attention" // {attention}
	EnvRowTodo      = "environment.row.todo"      // {todo}
	EnvRowBoth      = "environment.row.both"      // {todo, attention}
	EnvRowWaiting   = "environment.row.waiting"   // {}
	EnvRowOffline   = "environment.row.offline"   // {}
)

// EnvironmentCodes 全部说法（核对规格用；页面的句子表按规格生成的类型写全）
func EnvironmentCodes() []string {
	return []string{
		EnvSummaryOK, EnvSummaryAttention, EnvSummaryTodo, EnvSummaryBoth, EnvSummaryUnknown, EnvSummaryOffline, EnvSummaryWaiting,
		EnvTagVersion, EnvTagNodes, EnvTagIngress, EnvTagIngressUnknown, EnvTagNoIngress, EnvTagMesh, EnvTagMeshUnknown, EnvTagNoMesh, EnvTagNetwork,
		EnvTagApps, EnvTagNoApps, EnvTagArgoCD,
		EnvStateMissing, EnvStateOff, EnvStateNotYet, EnvStatePartly, EnvStateLook, EnvStateHarmless, EnvStateSampled, EnvStateTwice, EnvStateFull,
		EnvStateStopped, EnvStateNotReadIt, EnvStateEstimated,
		EnvIngressOff, EnvIngressNoMetrics, EnvIngressBlocked, EnvIngressNoPods, EnvIngressWaiting, EnvIngressQuiet, EnvIngressScrapesUnread, EnvIngressBackendsWhy, EnvIngressCoarseWhy,
		EnvIngressCiliumOnly, EnvIngressNotYet, EnvIngressUnknownKind, EnvIngressMixed, EnvIngressNone, EnvIngressUnread, EnvIngressOK, EnvIngressOKPlain, EnvIngressMissing,
		EnvLogsOff, EnvLogsIdle, EnvLogsQuiet, EnvLogsNoSuch, EnvLogsUnread, EnvLogsContainers, EnvLogsApps, EnvLogsBoth, EnvLogsMissing, EnvLogsTwiceWhy,
		EnvTracesNone, EnvTracesOK, EnvTracesQuiet, EnvTracesMissing, EnvSampledWhy, EnvSampledRawWhy, EnvNoPodInfoWhy, EnvAppsStrandedWhy,
		EnvUsageNoServer, EnvUsageEmpty, EnvUsageUnread, EnvUsageOK, EnvUsageMissing, EnvVolumesOK, EnvVolumesSome, EnvVolumesHost, EnvVolumesDisk, EnvVolumesMachine, EnvVolumesMixed, EnvMachinesOK, EnvMachinesWaiting, EnvMachinesSilent, EnvMachinesUnread, EnvMachinesDropped,
		EnvNodesOK, EnvNodesPartly, EnvNodesNone, EnvNodesMissing, EnvWindowsWhy, EnvVirtualWhy, EnvTemperatureWhy, EnvTemperatureFew,
		EnvProbesOK, EnvProbesNone, EnvProbesNoExport, EnvProbesUnread, EnvInsideWhy,
		EnvDropsOK, EnvDropsOff, EnvDropsNothing, EnvDropsMissing, EnvDropsOther, EnvDropsUnknown, EnvDropsUnread, EnvDropsNotQueried,
		EnvStoreOK, EnvStoreSteady, EnvStoreNew, EnvStoreFull, EnvStoreUnread,
		EnvStationOK, EnvStationAlone, EnvStationOld, EnvK8sOK, EnvK8sUnread, EnvStarting, EnvTelemetryNone, EnvTelemetryDown, EnvTelemetryStore, EnvTelemetryGone,
		EnvEtcdDatastore, EnvMeshWhy, EnvMeshUnknown, EnvRetiredWhy,
		EnvRowOK, EnvRowAttention, EnvRowTodo, EnvRowBoth, EnvRowWaiting, EnvRowOffline,
	}
}
