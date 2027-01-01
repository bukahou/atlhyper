package model

import "AtlHyper/atlhyper_master/shared/aiops"

// DetectorKey 能关的系统自带检测（与规格的 DetectorKey 枚举一致，测试核对）
type DetectorKey string

const (
	// DetectorBaseline 和平时比：每项指标与它自己的指数平均比，偏离超过几倍标准差算异常
	DetectorBaseline DetectorKey = "baseline"
	// DetectorSustained 持续变差：一个服务和前几天同一时刻、和变差之前都比，差得多并且一直没好（经 AIOps 引擎，开事件）
	DetectorSustained DetectorKey = "sustained"
	// DetectorContainer 容器出问题：反复崩溃、内存超限被杀、拉不到镜像、配置错误、刚崩溃过、就绪检查没过
	DetectorContainer DetectorKey = "container"
	// DetectorJobFailed Job 失败：K8s 判定 Job 失败（Failed / FailureTarget 条件）后一段时间内出信号，主体归到它的定时任务（经 AIOps 引擎，开事件）
	DetectorJobFailed DetectorKey = "job_failed"
	// DetectorRolloutStuck 发布卡住：一次发布过了期限（K8s 的 progressDeadlineSeconds，没写为 10 分钟）还没完成（经 AIOps 引擎，开事件）
	DetectorRolloutStuck DetectorKey = "rollout_stuck"
	// DetectorMemoryFilling 内存快到上限：设了内存上限的容器一直在涨，照这样一天之内会到上限（经 AIOps 引擎，开事件）
	DetectorMemoryFilling DetectorKey = "memory_filling"
	// DetectorAgentOffline Agent 失联：心跳超过一段时间没更新（通知模块的心跳告警）
	DetectorAgentOffline DetectorKey = "agent_offline"
	// DetectorTelemetryGap 监控数据断了：最新一条指标、链路、日志都旧了一段时间，或存监控数据的库查不了（通知模块的告警来源）
	DetectorTelemetryGap DetectorKey = "telemetry_gap"
	// DetectorNodeAgentGone 节点的监控断了：一台节点上的 Agent 一段时间没有读数，上面的应用照常（通知模块的告警来源）
	DetectorNodeAgentGone DetectorKey = "node_agent_gone"
	// DetectorProbeUnreachable 从外面打不开：同一个入口的外部探测连续失败够次数（告警条件模块的自带条件，开事件）；
	// 之后一段时间里每一次都打得开才算恢复
	DetectorProbeUnreachable DetectorKey = "probe_unreachable"
	// DetectorCertExpiring 证书快到期：剩余天数不足且回看期内没有续期迹象（告警条件模块的自带条件，开事件）
	DetectorCertExpiring DetectorKey = aiops.DetectorCertExpiring
	// DetectorMachineSilent 机器没有声音了：一台不在 K8s 里的机器一段时间没有数据（告警条件模块的自带条件，开事件）；几台同时停的算一起
	DetectorMachineSilent DetectorKey = aiops.DetectorMachineSilent
	// DetectorScriptFailed、DetectorScriptLate 外面的机器上的脚本：最近一次跑失败了、过了该跑的时刻还没有跑（同上，开事件）
	DetectorScriptFailed DetectorKey = aiops.DetectorScriptFailed
	DetectorScriptLate   DetectorKey = aiops.DetectorScriptLate
	// DetectorContainerStopped 外面的机器上的 Docker 容器停了、没有再起来（同上，开事件）
	DetectorContainerStopped DetectorKey = aiops.DetectorContainerStopped
	// DetectorDiskFilling 盘快满了：节点的数据盘，与外面的机器的各块盘（同上，开事件）；节点的系统盘由「和平时比」看
	DetectorDiskFilling DetectorKey = aiops.DetectorDiskFilling
	// DetectorMiddlewareTrouble 数据库、缓存出问题：集群里认得出的一套 TiDB、Redis（同上，开事件）；一直就这样的只在页面上说
	DetectorMiddlewareTrouble DetectorKey = aiops.DetectorMiddlewareTrouble
	// DetectorHardwareFailing 盘或内存要坏了：节点与外面的机器（同上，开事件）；第一次看见时就这样的只在页面上标
	DetectorHardwareFailing DetectorKey = aiops.DetectorHardwareFailing
	// DetectorPlatformHealth 集群底层：节点之间不通、磁盘写入很慢、etcd 或集群 DNS 不正常（经 AIOps 引擎，开在节点等对象上）
	DetectorPlatformHealth DetectorKey = "platform_health"
	// DetectorPlanWaiting 方案等你处理：建好了方案、要人批准或要人去别处改（不是检测，只是一样能关的通知；通知模块在管道里判）
	DetectorPlanWaiting DetectorKey = "plan_waiting"
)

// detectorLabels 各项的叫法（给模型读的上下文、发出的消息用）；与前端设置页的叫法一致
var detectorLabels = map[DetectorKey]string{
	DetectorBaseline:          "和平时比",
	DetectorSustained:         "持续变差",
	DetectorContainer:         "容器出问题",
	DetectorJobFailed:         "Job 失败",
	DetectorRolloutStuck:      "发布卡住",
	DetectorMemoryFilling:     "内存快到上限",
	DetectorAgentOffline:      "Station 失联",
	DetectorTelemetryGap:      "监控数据断了",
	DetectorNodeAgentGone:     "节点的监控断了",
	DetectorProbeUnreachable:  "从外面打不开",
	DetectorCertExpiring:      "证书快到期",
	DetectorMachineSilent:     "机器没有声音了",
	DetectorScriptFailed:      "脚本失败了",
	DetectorScriptLate:        "脚本没按时跑",
	DetectorContainerStopped:  "容器停了",
	DetectorDiskFilling:       "盘快满了",
	DetectorMiddlewareTrouble: "数据库、缓存出问题",
	DetectorHardwareFailing:   "盘或内存要坏了",
	DetectorPlatformHealth:    "集群底层",
	DetectorPlanWaiting:       "方案等你处理",
}

// DetectorLabel 一项自带检测的叫法；没登记的原样
func DetectorLabel(key string) string {
	if l, ok := detectorLabels[DetectorKey(key)]; ok {
		return l
	}
	return key
}

// DetectorKeys 页面上的顺序
var DetectorKeys = []DetectorKey{DetectorBaseline, DetectorSustained, DetectorContainer, DetectorMemoryFilling, DetectorRolloutStuck, DetectorJobFailed, DetectorAgentOffline, DetectorTelemetryGap, DetectorNodeAgentGone, DetectorMachineSilent, DetectorScriptFailed, DetectorScriptLate, DetectorContainerStopped, DetectorDiskFilling, DetectorHardwareFailing, DetectorMiddlewareTrouble, DetectorPlatformHealth, DetectorProbeUnreachable, DetectorCertExpiring, DetectorPlanWaiting}

// Detector 一项自带检测：开没开、怎么判（参数只读）
type Detector struct {
	Key     DetectorKey    `json:"key"`
	Enabled bool           `json:"enabled"`
	Opens   string         `json:"opens"` // 过线后开事件（incident）还是只发告警（alert）
	Params  DetectorParams `json:"params"`
}

// 自带检测过线后做什么（Detector.Opens）
const (
	DetectorOpensIncident = "incident" // 开事件：进故障链、按设置自动调查、可以认领
	DetectorOpensAlert    = "alert"    // 只发告警
)

// DetectorOpens 每项过线后做什么：Agent 失联、监控数据断了、节点的监控断了、方案等你处理只发通知（不是业务故障，在通知模块里判），其余开事件
// （和平时比、持续变差、容器出问题、内存快到上限、发布卡住、Job 失败、集群底层经 AIOps 引擎；从外面打不开、证书快到期、说外面的机器的几项、盘快满了、盘或内存要坏了、数据库、缓存出问题经告警条件模块的自带条件）
func DetectorOpens(key DetectorKey) string {
	if key == DetectorAgentOffline || key == DetectorTelemetryGap || key == DetectorNodeAgentGone || key == DetectorPlanWaiting {
		return DetectorOpensAlert
	}
	return DetectorOpensIncident
}

// DetectorParams 判断用的参数，每项只填自己用到的
type DetectorParams struct {
	// 和平时比
	Sigma         float64 `json:"sigma,omitempty"`         // 偏离超过几倍标准差
	WindowSamples int     `json:"windowSamples,omitempty"` // 指数平均大约看最近多少次采样
	WarmupSamples int     `json:"warmupSamples,omitempty"` // 新对象先学多少次采样才判
	// 波动很小时标准差至少按平时值的百分之几算（日志条数至少按平方根，累计重启次数不设下限）
	SigmaFloorPercent float64 `json:"sigmaFloorPercent,omitempty"`
	// 错误率的标准差至少按几个百分点算（错误率平时常是 0，不按比例）
	ErrorRateSigmaFloorPoints float64 `json:"errorRateSigmaFloorPoints,omitempty"`
	// 两条固定的线：服务 P99 过几毫秒、集群最近 ErrorLogSeconds 秒的错误日志过几条就算；平时就这样的要到平时的 OverUsualTimes 倍
	SlowP99Ms       float64 `json:"slowP99Ms,omitempty"`
	ErrorLogCount   int     `json:"errorLogCount,omitempty"`
	ErrorLogSeconds int     `json:"errorLogSeconds,omitempty"`
	OverUsualTimes  float64 `json:"overUsualTimes,omitempty"`
	// 持续变差（和前几天同一时刻、和变差之前都比）
	WorseDays              int     `json:"worseDays,omitempty"`              // 比前几天
	WorseErrorPercent      float64 `json:"worseErrorPercent,omitempty"`      // 错误率至少百分之几
	WorseErrorTimes        float64 `json:"worseErrorTimes,omitempty"`        // 并且是平时的几倍
	WorseManyErrorsPercent float64 `json:"worseManyErrorsPercent,omitempty"` // 错误率过了它，持续 worseHoldManySeconds 就算
	WorseLatencyTimes      float64 `json:"worseLatencyTimes,omitempty"`      // P95 是平时的几倍
	WorseSlowerMs          float64 `json:"worseSlowerMs,omitempty"`          // 并且至少慢这么多毫秒
	WorseLogTimes          float64 `json:"worseLogTimes,omitempty"`          // 错误日志是平时的几倍
	WorseRequestsPercent   float64 `json:"worseRequestsPercent,omitempty"`   // 请求只剩平时的百分之几
	WorseHoldSeconds       int     `json:"worseHoldSeconds,omitempty"`       // 一直这样多久才算
	WorseHoldManySeconds   int     `json:"worseHoldManySeconds,omitempty"`
	WorseNoRequestSeconds  int     `json:"worseNoRequestSeconds,omitempty"` // 一个请求都没有时，多久就算
	// 整个服务的 P95 看不出来时逐个接口和自己平时比：P95 到平时的几倍、最近 15 分钟至少几个请求、一直这样多久
	WorseOperationTimes       float64 `json:"worseOperationTimes,omitempty"`
	WorseOperationRequests    int     `json:"worseOperationRequests,omitempty"`
	WorseOperationHoldSeconds int     `json:"worseOperationHoldSeconds,omitempty"`
	// 容器出问题
	Reasons            []string `json:"reasons,omitempty"`            // 算作出问题的容器状态代码
	RecentCrashSeconds int      `json:"recentCrashSeconds,omitempty"` // 运行中但这么久内崩溃过也算
	// 崩溃之后重新就绪、一直就绪满这么久的，不等满 RecentCrashSeconds 就不再算
	RecentCrashStableSeconds int `json:"recentCrashStableSeconds,omitempty"`
	// 这一次崩溃之前这么久里还崩过的（近期第二次起），不提前结束、照旧算满 RecentCrashSeconds
	RecentCrashRepeatSeconds int `json:"recentCrashRepeatSeconds,omitempty"`
	// 内存快到上限
	MemoryAheadSeconds    int `json:"memoryAheadSeconds,omitempty"` // 照现在的样子涨，多久以内会到上限的才说
	MemoryRiseSeconds     int `json:"memoryRiseSeconds,omitempty"`  // 至少连着涨多久才判
	MemoryNearPercent     int `json:"memoryNearPercent,omitempty"`  // 用到上限的百分之几以上才说
	MemoryNewPercent      int `json:"memoryNewPercent,omitempty"`   // 认识它不满 memoryKnownDays 天的，用到百分之几
	MemoryKnownDays       int `json:"memoryKnownDays,omitempty"`
	MemoryLongRisePercent int `json:"memoryLongRisePercent,omitempty"` // 整整涨了一天没落回来过的，用到百分之几
	MemoryUsualDays       int `json:"memoryUsualDays,omitempty"`       // 比最近几天自己停下来过的最高处还高才说
	// 发布卡住
	RolloutDeadlineSeconds int `json:"rolloutDeadlineSeconds,omitempty"` // 工作负载没写期限时，多久没有进展算卡住
	// Job 失败
	JobFailedWindowSeconds int `json:"jobFailedWindowSeconds,omitempty"` // 判定失败后这么久内算（之后留在历史里的不算）；定时任务建的算到它下一次成功
	// Agent 失联
	OfflineSeconds int `json:"offlineSeconds,omitempty"` // 心跳超过这么久没更新算失联
	// 监控数据断了
	TelemetryGapSeconds    int `json:"telemetryGapSeconds,omitempty"`    // 最新一条数据旧到这么久才通知
	TelemetrySteadySeconds int `json:"telemetrySteadySeconds,omitempty"` // 数据连着来满这么久才算恢复
	// 节点的监控断了
	NodeAgentGoneSeconds int `json:"nodeAgentGoneSeconds,omitempty"` // 一台节点断满这么久才通知
	// 机器没有声音了
	MachineSilentSeconds int `json:"machineSilentSeconds,omitempty"` // 多久没有数据才算
	// 脚本没按时跑：跑过几次才判；过了该跑的时刻再等平时间隔的一半，最少、最多各多久
	ScriptRuns            int `json:"scriptRuns,omitempty"`
	ScriptGraceMinSeconds int `json:"scriptGraceMinSeconds,omitempty"`
	ScriptGraceMaxSeconds int `json:"scriptGraceMaxSeconds,omitempty"`
	// 容器停了：停多久没有起来才算；停之前开满多久才当成平时开着的，compose 的与单独起的各多久
	ContainerGoneSeconds       int `json:"containerGoneSeconds,omitempty"`
	ContainerComposeRanSeconds int `json:"containerComposeRanSeconds,omitempty"`
	ContainerRanSeconds        int `json:"containerRanSeconds,omitempty"`
	// 从外面打不开
	FailAfter            int `json:"failAfter,omitempty"`            // 默认连续失败几次（每个入口可以单独改）
	ProbeIntervalSeconds int `json:"probeIntervalSeconds,omitempty"` // 默认多久打一次
	RecoverSeconds       int `json:"recoverSeconds,omitempty"`       // 之后多久里每一次都打得开才算恢复（中间失败一次重新计时）
	// 证书快到期
	CertWarnDays          int `json:"certWarnDays,omitempty"`          // 剩余不到几天
	CertRenewLookbackDays int `json:"certRenewLookbackDays,omitempty"` // 回看几天有没有续期
	// 集群底层
	PlatformIntervalSeconds  int     `json:"platformIntervalSeconds,omitempty"` // 多久查一轮
	PlatformBadRounds        int     `json:"platformBadRounds,omitempty"`       // 连着几轮不正常才算
	PlatformSlowMs           float64 `json:"platformSlowMs,omitempty"`          // etcd、DNS 答得比这慢也算不正常
	DiskWriteHighMs          float64 `json:"diskWriteHighMs,omitempty"`         // 平时快的盘：写入平均过了它、满 diskWriteHighSeconds
	DiskWriteHighSeconds     int     `json:"diskWriteHighSeconds,omitempty"`
	DiskWriteCriticalMs      float64 `json:"diskWriteCriticalMs,omitempty"` // 所有的盘：写入平均过了它、满 diskWriteCriticalSeconds
	DiskWriteCriticalSeconds int     `json:"diskWriteCriticalSeconds,omitempty"`
	// 盘快满了：数据盘照现在的速度几天内会满、只剩不到百分之几（要注意与要紧），系统盘用到百分之几
	DiskFillWarnDays        int     `json:"diskFillWarnDays,omitempty"`
	DiskFillCritDays        int     `json:"diskFillCritDays,omitempty"`
	DiskFillWarnLeftPercent float64 `json:"diskFillWarnLeftPercent,omitempty"`
	DiskFillCritLeftPercent float64 `json:"diskFillCritLeftPercent,omitempty"`
	DiskFillSystemPercent   float64 `json:"diskFillSystemPercent,omitempty"`
	// 数据库、缓存出问题：连着多久才说、都没有了多久才算好；内存（不会淘汰的）、连接用到上限的百分之几（要注意与要紧）；
	// 从的落后多少 MiB 或多久没有收到主的数据；淘汰到平时的几倍
	MiddlewareTellSeconds   int     `json:"middlewareTellSeconds,omitempty"`
	MiddlewareBackSeconds   int     `json:"middlewareBackSeconds,omitempty"`
	MiddlewareFullPercent   float64 `json:"middlewareFullPercent,omitempty"`
	MiddlewareCritPercent   float64 `json:"middlewareCritPercent,omitempty"`
	MiddlewareLagMiB        int     `json:"middlewareLagMiB,omitempty"`
	MiddlewareSilentSeconds int     `json:"middlewareSilentSeconds,omitempty"`
	MiddlewareEvictTimes    float64 `json:"middlewareEvictTimes,omitempty"`
	// 盘或内存要坏了：寿命用掉百分之几、照这样几天内到头、内存一天纠了几次；读不出的扇区几天没有再变多才算好
	HardwareWearPercent  int `json:"hardwareWearPercent,omitempty"`
	HardwareWearOutDays  int `json:"hardwareWearOutDays,omitempty"`
	HardwareMemoryPerDay int `json:"hardwareMemoryPerDay,omitempty"`
	HardwareGrowingDays  int `json:"hardwareGrowingDays,omitempty"`
}

// DetectorList 自带检测的列表
type DetectorList struct {
	Detectors []Detector `json:"detectors"`
}

// DetectorUpdate PUT 的请求体；enabled 必填（缺了不当成关）
type DetectorUpdate struct {
	Enabled *bool `json:"enabled"`
}
