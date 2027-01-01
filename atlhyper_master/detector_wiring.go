package atlhyper_master

import (
	"context"
	"math"
	"time"

	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/memoryfill"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/machines/containers"
	"AtlHyper/atlhyper_master/machines/scripts"
	"AtlHyper/atlhyper_master/middleware/middlewaretroubles"
	"AtlHyper/atlhyper_master/notify/notifier/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	logmodel "AtlHyper/model/log"
	"AtlHyper/model/probe"
)

// detectorParams 设置页「怎么判断」的参数，取自各检测自己的常量（不另写一份）
func detectorParams(heartbeatExpire time.Duration) map[model.DetectorKey]model.DetectorParams {
	return map[model.DetectorKey]model.DetectorParams{
		model.DetectorBaseline: {
			Sigma: aiops.AnomalyThreshold,
			// 指数平均的 α = 2 / (窗口 + 1)
			WindowSamples: int(math.Round(2/aiops.DefaultAlpha - 1)),
			WarmupSamples: aiops.ColdStartMinCount,
			// σ 的下限（与异常检测、平时的范围同一份）：一般指标按平时值的比例，错误率按百分点
			SigmaFloorPercent:         aiops.UsualSigmaFloorRatio * 100,
			ErrorRateSigmaFloorPoints: aiops.UsualIngressErrorRateSigmaFloor,
			SlowP99Ms:                 apm.HighP99LatencyMs, ErrorLogCount: baseline.LogErrorSpikeCount, ErrorLogSeconds: int(logmodel.SummaryWindow.Seconds()),
			OverUsualTimes: sustained.OverUsualTimes,
		},
		model.DetectorSustained: {
			WorseDays: sustained.CompareDays, WorseErrorPercent: sustained.MinErrorPercent, WorseErrorTimes: sustained.ErrorTimes, WorseManyErrorsPercent: sustained.ManyErrorsPercent,
			WorseLatencyTimes: sustained.LatencyTimes, WorseSlowerMs: sustained.MinSlowerMs, WorseLogTimes: sustained.LogTimes, WorseRequestsPercent: sustained.RequestsLeftPercent,
			WorseOperationTimes: sustained.OperationTimes, WorseOperationRequests: sustained.OperationRequests, WorseOperationHoldSeconds: int(sustained.OperationHold.Seconds()),
			WorseHoldSeconds: int(sustained.Hold.Seconds()), WorseHoldManySeconds: int(sustained.HoldMany.Seconds()), WorseNoRequestSeconds: int(sustained.NoRequestFor.Seconds()),
		},
		model.DetectorContainer: {
			Reasons:                  baseline.ContainerAnomalyReasons,
			RecentCrashSeconds:       int(baseline.RecentCrashWindow.Seconds()),
			RecentCrashStableSeconds: int(baseline.RecentCrashStableReady.Seconds()),
			RecentCrashRepeatSeconds: int(baseline.RepeatCrashWindow.Seconds()),
		},
		model.DetectorMemoryFilling: {
			MemoryAheadSeconds: int(memoryfill.Ahead.Seconds()), MemoryRiseSeconds: int(memoryfill.MinRise.Seconds()), MemoryNearPercent: memoryfill.NearPercent, MemoryNewPercent: memoryfill.NewNearPercent,
			MemoryKnownDays: int(memoryfill.KnownAfter.Hours() / 24), MemoryLongRisePercent: memoryfill.LongRisePercent, MemoryUsualDays: memoryfill.UsualDays,
		},
		model.DetectorRolloutStuck:     {RolloutDeadlineSeconds: int(cluster.DefaultProgressDeadline.Seconds())},
		model.DetectorJobFailed:        {JobFailedWindowSeconds: int(baseline.RecentJobFailureWindow.Seconds())},
		model.DetectorAgentOffline:     {OfflineSeconds: int(heartbeatExpire.Seconds())},
		model.DetectorTelemetryGap:     {TelemetryGapSeconds: int(source.TelemetryGapNotifyAfter.Seconds()), TelemetrySteadySeconds: int(source.TelemetryGapSteady.Seconds())},
		model.DetectorNodeAgentGone:    {NodeAgentGoneSeconds: int(nodeagents.TellAfter.Seconds())},
		model.DetectorMachineSilent:    {MachineSilentSeconds: int(machines.SilentAfter.Seconds())},
		model.DetectorScriptFailed:     {},
		model.DetectorScriptLate:       {ScriptRuns: scripts.MinRuns, ScriptGraceMinSeconds: int(scripts.MinGrace.Seconds()), ScriptGraceMaxSeconds: int(scripts.MaxGrace.Seconds())},
		model.DetectorContainerStopped: {ContainerGoneSeconds: int(containers.GoneAfter.Seconds()), ContainerComposeRanSeconds: int(containers.ComposeRan.Seconds()), ContainerRanSeconds: int(containers.OtherRan.Seconds())},
		model.DetectorProbeUnreachable: {FailAfter: probe.DefaultFail, ProbeIntervalSeconds: probe.DefaultInterval, RecoverSeconds: model.ProbeRecoverSeconds},
		model.DetectorCertExpiring:     {CertWarnDays: model.ProbeCertWarnDays, CertRenewLookbackDays: model.ProbeCertRenewLookbackDays},
		model.DetectorDiskFilling: {DiskFillWarnDays: model.DataDiskWarnDays, DiskFillCritDays: model.DataDiskCritDays, DiskFillWarnLeftPercent: model.DataDiskWarnLeftPct,
			DiskFillCritLeftPercent: model.DataDiskCritLeftPct, DiskFillSystemPercent: model.ResourceCritPct},
		model.DetectorHardwareFailing: {HardwareWearPercent: model.HealthWearWarnPct, HardwareWearOutDays: model.HealthWearOutDays, HardwareMemoryPerDay: model.HealthMemoryPerDay, HardwareGrowingDays: model.HealthGrowingDays},
		model.DetectorMiddlewareTrouble: {MiddlewareTellSeconds: int(model.MiddlewareTellAfter.Seconds()), MiddlewareBackSeconds: int(model.MiddlewareBackAfter.Seconds()),
			MiddlewareFullPercent: model.MiddlewareFullWarnPct, MiddlewareCritPercent: model.MiddlewareFullCritPct, MiddlewareLagMiB: model.MiddlewareLagBytes >> 20,
			MiddlewareSilentSeconds: model.MiddlewareSilentSeconds, MiddlewareEvictTimes: model.MiddlewareEvictTimes},
		model.DetectorPlatformHealth: {
			PlatformIntervalSeconds: int(cluster.PlatformCheckInterval.Seconds()), PlatformBadRounds: cluster.PlatformBadRounds, PlatformSlowMs: cluster.PlatformSlowMs,
			DiskWriteHighMs: model.DiskWriteHighMs, DiskWriteHighSeconds: int(model.DiskWriteHighFor.Seconds()),
			DiskWriteCriticalMs: model.DiskWriteCriticalMs, DiskWriteCriticalSeconds: int(model.DiskWriteCriticalFor.Seconds()),
		},
	}
}

// wireObjectDetectors 自带检测「盘快满了」由容量的预测判，吊销了的机器的盘不再列、不再判；「盘或内存要坏了」由 hosthealth 判；「数据库、缓存出问题」说过什么记在设置表里
func wireObjectDetectors(conditions *alertcond.Service, forecasts *capacity.Service, health *hosthealth.Book, outside *machines.Service, store datahub.Store, settings database.SettingsRepository) {
	forecasts.SetMachines(outside)
	conditions.SetDisks(forecasts)
	health.SetMachines(outside)
	conditions.SetHardware(health)
	conditions.SetMiddleware(middlewaretroubles.NewWatcher(store, store, settings))
}

// newDetectorSwitches 自带检测的开关：启动时读库，读不出来就启动失败
func newDetectorSwitches(ctx context.Context, repo database.NotifyDetectorRepository, heartbeatExpire time.Duration) (*detectorswitch.SwitchService, error) {
	s := detectorswitch.NewSwitchService(repo, detectorParams(heartbeatExpire))
	if err := s.Load(ctx); err != nil {
		return nil, err
	}
	return s, nil
}
