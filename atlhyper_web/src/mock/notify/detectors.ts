/**
 * 系统自带检测的演示数据（没有 notify.manage 时整页展示）
 */
import type { DetectorList } from "@/api/detectors";

export const MOCK_DETECTORS: DetectorList = {
  detectors: [
    { key: "baseline", enabled: true, params: { sigma: 3, windowSamples: 60, warmupSamples: 100 } },
    {
      key: "container",
      enabled: true,
      params: { reasons: ["CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "RecentCrash", "NotReady"], recentCrashSeconds: 600 },
    },
    { key: "agent_offline", enabled: true, params: { offlineSeconds: 45 } },
    { key: "probe_unreachable", enabled: true, params: { failAfter: 3, probeIntervalSeconds: 30 } },
    { key: "cert_expiring", enabled: true, params: { certWarnDays: 7, certRenewLookbackDays: 3 } },
  ],
};
