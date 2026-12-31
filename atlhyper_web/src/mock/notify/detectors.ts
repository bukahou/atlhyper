/**
 * 系统自带检测的演示数据（没有 notify.manage 时整页展示）
 */
import type { DetectorList } from "@/api/detectors";

export const MOCK_DETECTORS: DetectorList = {
  detectors: [
    { key: "baseline", enabled: true, opens: "incident", params: { sigma: 3, windowSamples: 60, warmupSamples: 100, sigmaFloorPercent: 5, errorRateSigmaFloorPoints: 0.5, slowP99Ms: 5000, errorLogCount: 500, errorLogSeconds: 300, overUsualTimes: 3 } },
    {
      key: "sustained",
      enabled: true,
      opens: "incident",
      params: { worseDays: 7, worseErrorPercent: 1, worseErrorTimes: 5, worseManyErrorsPercent: 10, worseLatencyTimes: 1.5, worseSlowerMs: 50, worseLogTimes: 5, worseRequestsPercent: 40, worseHoldSeconds: 600, worseHoldManySeconds: 120, worseNoRequestSeconds: 300, worseOperationTimes: 2, worseOperationRequests: 50, worseOperationHoldSeconds: 1200 },
    },
    {
      key: "container",
      enabled: true,
      opens: "incident",
      params: { reasons: ["CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "RecentCrash", "NotReady"], recentCrashSeconds: 600, recentCrashStableSeconds: 300, recentCrashRepeatSeconds: 1800 },
    },
    {
      key: "memory_filling",
      enabled: true,
      opens: "incident",
      params: { memoryAheadSeconds: 86400, memoryRiseSeconds: 10800, memoryNearPercent: 70, memoryNewPercent: 85, memoryKnownDays: 3, memoryLongRisePercent: 65, memoryUsualDays: 8 },
    },
    { key: "rollout_stuck", enabled: true, opens: "incident", params: { rolloutDeadlineSeconds: 600 } },
    { key: "job_failed", enabled: true, opens: "incident", params: { jobFailedWindowSeconds: 900 } },
    { key: "agent_offline", enabled: true, opens: "alert", params: { offlineSeconds: 45 } },
    { key: "telemetry_gap", enabled: true, opens: "alert", params: { telemetryGapSeconds: 600, telemetrySteadySeconds: 300 } },
    { key: "node_agent_gone", enabled: true, opens: "alert", params: { nodeAgentGoneSeconds: 900 } },
    { key: "machine_silent", enabled: true, opens: "incident", params: { machineSilentSeconds: 300 } },
    { key: "machine_script_failed", enabled: true, opens: "incident", params: {} },
    { key: "machine_script_late", enabled: true, opens: "incident", params: { scriptRuns: 3, scriptGraceMinSeconds: 600, scriptGraceMaxSeconds: 21600 } },
    { key: "machine_container_stopped", enabled: true, opens: "incident", params: { containerGoneSeconds: 300, containerComposeRanSeconds: 600, containerRanSeconds: 86400 } },
    { key: "disk_filling", enabled: true, opens: "incident", params: { diskFillWarnDays: 30, diskFillCritDays: 7, diskFillWarnLeftPercent: 5, diskFillCritLeftPercent: 2, diskFillSystemPercent: 90 } },
    { key: "hardware_failing", enabled: true, opens: "incident", params: { hardwareWearPercent: 90, hardwareWearOutDays: 90, hardwareMemoryPerDay: 10, hardwareGrowingDays: 7 } },
    { key: "middleware_trouble", enabled: true, opens: "incident", params: { middlewareTellSeconds: 300, middlewareBackSeconds: 600, middlewareFullPercent: 80, middlewareCritPercent: 95, middlewareLagMiB: 64, middlewareSilentSeconds: 30, middlewareEvictTimes: 3 } },
    {
      key: "platform_health",
      enabled: true,
      opens: "incident",
      params: { platformIntervalSeconds: 30, platformBadRounds: 3, platformSlowMs: 1000, diskWriteHighMs: 100, diskWriteHighSeconds: 120, diskWriteCriticalMs: 1000, diskWriteCriticalSeconds: 60 },
    },
    { key: "probe_unreachable", enabled: true, opens: "incident", params: { failAfter: 3, probeIntervalSeconds: 30, recoverSeconds: 600 } },
    { key: "cert_expiring", enabled: true, opens: "incident", params: { certWarnDays: 7, certRenewLookbackDays: 3 } },
    { key: "plan_waiting", enabled: true, opens: "alert", params: {} },
  ],
};
