/**
 * 系统自带检测「怎么判断」那一句（纯函数：只把后端给的参数填进文案，判断都在后端）
 */
import type { Detector, DetectorReason } from "@/api/detectors";
import type { UiTranslations } from "@/types/i18n-ui";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";

type NotifyCopy = UiTranslations["notify"];

export function detectorHow(d: Detector, copy: NotifyCopy): string {
  const b = copy.cond.builtin;
  // 心跳的门槛常在一分钟以内（如 45 秒）：不足一分钟时写秒，⛔ 不四舍五入成「1 分钟」
  const span = (s: number) => (s < 60 ? fill(copy.duration.seconds, { n: s }) : spanText(s, copy.duration));
  const msUnits = { ms: copy.duration.ms, s: copy.duration.seconds };
  const p = d.params;
  switch (d.key) {
    case "baseline":
      return fill(b.how.baseline, {
        window: p.windowSamples ?? 0,
        sigma: p.sigma ?? 0,
        warmup: p.warmupSamples ?? 0,
        floorPct: p.sigmaFloorPercent ?? 0,
        errorFloor: p.errorRateSigmaFloorPoints ?? 0,
        p99Line: msText(p.slowP99Ms ?? 0, msUnits),
        logSpan: span(p.errorLogSeconds ?? 0),
        logLine: p.errorLogCount ?? 0,
        usualTimes: p.overUsualTimes ?? 0,
      });
    case "sustained":
      return fill(b.how.sustained, {
        days: p.worseDays ?? 0,
        errorPct: p.worseErrorPercent ?? 0,
        errorTimes: p.worseErrorTimes ?? 0,
        latencyTimes: p.worseLatencyTimes ?? 0,
        slower: msText(p.worseSlowerMs ?? 0, msUnits),
        opTimes: p.worseOperationTimes ?? 0,
        opRequests: p.worseOperationRequests ?? 0,
        opHold: span(p.worseOperationHoldSeconds ?? 0),
        logTimes: p.worseLogTimes ?? 0,
        left: p.worseRequestsPercent ?? 0,
        hold: span(p.worseHoldSeconds ?? 0),
        many: p.worseManyErrorsPercent ?? 0,
        holdMany: span(p.worseHoldManySeconds ?? 0),
        none: span(p.worseNoRequestSeconds ?? 0),
      });
    case "container": {
      // 两个代码同一个说法（拉不到镜像）时只写一次
      const labels = (p.reasons ?? []).map((r: DetectorReason) =>
        fill(b.reasons[r], {
          d: span(p.recentCrashSeconds ?? 0),
          s: span(p.recentCrashStableSeconds ?? 0),
          r: span(p.recentCrashRepeatSeconds ?? 0),
        }),
      );
      return fill(b.how.container, { reasons: Array.from(new Set(labels)).join(b.reasonSep) });
    }
    case "memory_filling":
      return fill(b.how.memory_filling, {
        ahead: span(p.memoryAheadSeconds ?? 0),
        rise: span(p.memoryRiseSeconds ?? 0),
        near: p.memoryNearPercent ?? 0,
        fresh: p.memoryNewPercent ?? 0,
        days: p.memoryKnownDays ?? 0,
        long: p.memoryLongRisePercent ?? 0,
        usualDays: p.memoryUsualDays ?? 0,
      });
    case "rollout_stuck":
      return fill(b.how.rollout_stuck, { d: span(p.rolloutDeadlineSeconds ?? 0) });
    case "job_failed":
      return fill(b.how.job_failed, { d: span(p.jobFailedWindowSeconds ?? 0) });
    case "agent_offline":
      return fill(b.how.agent_offline, { d: span(p.offlineSeconds ?? 0) });
    case "telemetry_gap":
      return fill(b.how.telemetry_gap, { d: span(p.telemetryGapSeconds ?? 0), r: span(p.telemetrySteadySeconds ?? 0) });
    case "node_agent_gone":
      return fill(b.how.node_agent_gone, { d: span(p.nodeAgentGoneSeconds ?? 0) });
    case "platform_health":
      return fill(b.how.platform_health, {
        d: span(p.platformIntervalSeconds ?? 0),
        n: p.platformBadRounds ?? 0,
        slow: msText(p.platformSlowMs ?? 0, msUnits),
        high: msText(p.diskWriteHighMs ?? 0, msUnits),
        highFor: span(p.diskWriteHighSeconds ?? 0),
        critical: msText(p.diskWriteCriticalMs ?? 0, msUnits),
        criticalFor: span(p.diskWriteCriticalSeconds ?? 0),
      });
    case "machine_silent":
      return fill(b.how.machine_silent, { d: span(p.machineSilentSeconds ?? 0) });
    case "machine_script_failed":
      return b.how.machine_script_failed;
    case "machine_script_late":
      return fill(b.how.machine_script_late, { n: p.scriptRuns ?? 0, min: span(p.scriptGraceMinSeconds ?? 0), max: span(p.scriptGraceMaxSeconds ?? 0) });
    case "machine_container_stopped":
      return fill(b.how.machine_container_stopped, { gone: span(p.containerGoneSeconds ?? 0), compose: span(p.containerComposeRanSeconds ?? 0), other: span(p.containerRanSeconds ?? 0) });
    case "disk_filling":
      return fill(b.how.disk_filling, {
        warnDays: p.diskFillWarnDays ?? 0,
        critDays: p.diskFillCritDays ?? 0,
        warnLeft: p.diskFillWarnLeftPercent ?? 0,
        critLeft: p.diskFillCritLeftPercent ?? 0,
        system: p.diskFillSystemPercent ?? 0,
      });
    case "hardware_failing":
      return fill(b.how.hardware_failing, { wear: p.hardwareWearPercent ?? 0, days: p.hardwareWearOutDays ?? 0, memory: p.hardwareMemoryPerDay ?? 0, growing: p.hardwareGrowingDays ?? 0 });
    case "middleware_trouble":
      return fill(b.how.middleware_trouble, {
        full: p.middlewareFullPercent ?? 0,
        crit: p.middlewareCritPercent ?? 0,
        lag: p.middlewareLagMiB ?? 0,
        silent: span(p.middlewareSilentSeconds ?? 0),
        times: p.middlewareEvictTimes ?? 0,
        tell: span(p.middlewareTellSeconds ?? 0),
        back: span(p.middlewareBackSeconds ?? 0),
      });
    case "probe_unreachable":
      return fill(b.how.probe_unreachable, { n: p.failAfter ?? 0, d: span(p.probeIntervalSeconds ?? 0), r: span(p.recoverSeconds ?? 0) });
    case "cert_expiring":
      return fill(b.how.cert_expiring, { days: p.certWarnDays ?? 0, lookback: p.certRenewLookbackDays ?? 0 });
    case "plan_waiting":
      return b.how.plan_waiting;
  }
}
