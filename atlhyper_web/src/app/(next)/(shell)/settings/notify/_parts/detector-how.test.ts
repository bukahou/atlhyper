import { describe, expect, it } from "vitest";
import type { Detector } from "@/api/detectors";
import { uiEn } from "@/i18n/locales/ui-en";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import { detectorHow } from "./detector-how";

const baseline: Detector = {
  key: "baseline",
  enabled: true,
  opens: "incident",
  params: { sigma: 3, windowSamples: 60, warmupSamples: 100, sigmaFloorPercent: 5, errorRateSigmaFloorPoints: 0.5, slowP99Ms: 5000, errorLogCount: 500, errorLogSeconds: 300, overUsualTimes: 3 },
};

describe("detectorHow", () => {
  it("和平时比：写明标准差的下限（数字取自后端参数），累计重启次数不设下限", () => {
    const zh = detectorHow(baseline, uiZh.notify);
    expect(zh).toContain("偏离超过 3 倍标准差就算异常");
    expect(zh).toContain("波动很小时，标准差至少按平时值的 5% 算");
    expect(zh).toContain("错误率至少 0.5 个百分点");
    expect(zh).toContain("累计重启次数不设下限");

    const ja = detectorHow(baseline, uiJa.notify);
    expect(ja).toContain("平常値の 5%");
    expect(ja).toContain("0.5 ポイント");
    expect(ja).toContain("累計再起動回数");
  });

  it("和平时比：两条固定的线，平时就这样的除外（数字取自后端参数）", () => {
    expect(detectorHow(baseline, uiZh.notify)).toContain("服务的 P99 过 5 秒，集群 5 分钟里的错误日志过 500 条。平时本来就在线上下的，要到平时的 3 倍才算");
    expect(detectorHow(baseline, uiJa.notify)).toContain("普段の 3 倍");
  });

  it("下限的数字跟着参数变，不写死", () => {
    const zh = detectorHow({ ...baseline, params: { ...baseline.params, sigmaFloorPercent: 8, errorRateSigmaFloorPoints: 1.2 } }, uiZh.notify);
    expect(zh).toContain("平时值的 8% 算");
    expect(zh).toContain("错误率至少 1.2 个百分点");
  });

  it("内存快到上限：门槛都取自后端参数，三种语言都填满", () => {
    const params = { memoryAheadSeconds: 86400, memoryRiseSeconds: 10800, memoryNearPercent: 71, memoryNewPercent: 86, memoryKnownDays: 3, memoryLongRisePercent: 66, memoryUsualDays: 8 };
    for (const copy of [uiZh.notify, uiJa.notify, uiEn.notify]) {
      const text = detectorHow({ key: "memory_filling", enabled: true, opens: "incident", params }, copy);
      for (const n of ["71%", "86%", "66%", "8", "3"]) expect(text).toContain(n);
      expect(text).not.toMatch(/[{}]/);
    }
  });

  it("持续变差：差多少、持续多久都取自后端参数", () => {
    const d: Detector = {
      key: "sustained",
      enabled: true,
      opens: "incident",
      params: { worseDays: 7, worseErrorPercent: 1, worseErrorTimes: 5, worseManyErrorsPercent: 10, worseLatencyTimes: 1.5, worseSlowerMs: 50, worseLogTimes: 5, worseRequestsPercent: 40, worseHoldSeconds: 600, worseHoldManySeconds: 120, worseNoRequestSeconds: 300, worseOperationTimes: 2, worseOperationRequests: 50, worseOperationHoldSeconds: 1200 },
    };
    const zh = detectorHow(d, uiZh.notify);
    for (const part of ["前 7 天的同一时刻", "到 1% 以上、是平时的 5 倍", "P95 是平时的 1.5 倍、多出 50 毫秒以上", "满 10 分钟", "过了 10% 的满 2 分钟", "满 5 分钟一个都没有", "它的 P95 到自己平时的 2 倍、最近 15 分钟至少 50 个请求，这样满 20 分钟", "不到 40%"]) expect(zh).toContain(part);
    const ja = detectorHow(d, uiJa.notify);
    for (const part of ["過去 7 日", "普段の 1.5 倍", "10 分", "40% 未満"]) expect(ja).toContain(part);
    expect(zh + ja).not.toContain("{");
    // 三种语言都分成五行短句，每行一件事，不连成一大段
    for (const ui of [uiZh, uiJa, uiEn]) expect(detectorHow(d, ui.notify).split("\n")).toHaveLength(5);
  });

  it("发布卡住：没写期限时按多久算取自后端参数", () => {
    const d: Detector = { key: "rollout_stuck", enabled: true, opens: "incident", params: { rolloutDeadlineSeconds: 600 } };
    expect(detectorHow(d, uiZh.notify)).toContain("没写的按 10 分钟");
    expect(detectorHow(d, uiJa.notify)).toContain("指定がなければ 10 分");
  });

  it("Job 失败：写明判定失败后多久内算（时长取自后端参数）", () => {
    const d: Detector = { key: "job_failed", enabled: true, opens: "incident", params: { jobFailedWindowSeconds: 900 } };
    expect(detectorHow(d, uiZh.notify)).toContain("K8s 判定 Job 失败（重试次数用完、超过运行时限等）后 15 分钟内算");
    expect(detectorHow(d, uiJa.notify)).toContain("15 分以内");
  });

  it("从外面打不开写出恢复要多久（后端给的秒数）", () => {
    const d: Detector = { key: "probe_unreachable", enabled: true, opens: "incident", params: { failAfter: 3, probeIntervalSeconds: 30, recoverSeconds: 600 } };
    expect(detectorHow(d, uiZh.notify)).toContain("之后 10 分钟里每一次都打得开才算恢复");
    expect(detectorHow(d, uiJa.notify)).toContain("その後 10 分のあいだ毎回アクセスできて初めて回復");
  });

  it("容器出问题：刚崩溃过写明算多久、重新就绪后稳定多久提前不算、之前多久内崩过的不提前（时长取自后端参数）", () => {
    const d: Detector = {
      key: "container",
      enabled: true,
      opens: "incident",
      params: { reasons: ["RecentCrash"], recentCrashSeconds: 600, recentCrashStableSeconds: 300, recentCrashRepeatSeconds: 1800 },
    };
    expect(detectorHow(d, uiZh.notify)).toBe(
      "容器出现以下任一情况：10 分钟内崩溃过（之后重新就绪、一直就绪满 5 分钟的，提前不算；这次之前 30 分钟内已经崩过的不提前）；因内存超限被终止的，只有一次、马上又起来了也通知一条，同一个工作负载 24 小时里又来的不每次都发",
    );
    expect(detectorHow(d, uiJa.notify)).toContain(
      "10 分以内にクラッシュした（その後 Ready に戻って 5 分続いたら、その時点で対象外。ただし、その前 30 分以内にもクラッシュしていた場合は早めに外さない）",
    );
  });

  it("Station 失联不足一分钟时写秒", () => {
    expect(detectorHow({ key: "agent_offline", enabled: true, opens: "alert", params: { offlineSeconds: 45 } }, uiZh.notify)).toBe("Station 超过 45 秒没有上报心跳：Station 停了，或它所在的那台节点和主控之间不通");
  });

  it("监控数据断了：断多久才说、连着来多久才算恢复", () => {
    const d: Detector = { key: "telemetry_gap", enabled: true, opens: "alert", params: { telemetryGapSeconds: 600, telemetrySteadySeconds: 300 } };
    expect(detectorHow(d, uiZh.notify)).toContain("超过 10 分钟没有新的指标、链路、日志");
    expect(detectorHow(d, uiZh.notify)).toContain("数据连着来满 5 分钟才算恢复");
  });

  it("节点的监控断了：断多久才说、什么时候不说", () => {
    const d: Detector = { key: "node_agent_gone", enabled: true, opens: "alert", params: { nodeAgentGoneSeconds: 900 } };
    expect(detectorHow(d, uiZh.notify)).toContain("超过 15 分钟没有送来读数");
    expect(detectorHow(d, uiZh.notify)).toContain("没就绪、被封锁的不另说");
  });

  it("方案等你处理：没有参数，写明什么时候说、哪一档才会有", () => {
    const d: Detector = { key: "plan_waiting", enabled: true, opens: "alert", params: {} };
    expect(detectorHow(d, uiZh.notify)).toContain("要人批准才能动手");
    expect(detectorHow(d, uiZh.notify)).toContain("要去别处改的写明改哪里");
    expect(detectorHow(d, uiZh.notify)).toContain("「批准后动手」以上才会有方案");
  });

  it("集群底层：几轮、两条磁盘的线都从后端给的参数来", () => {
    const d: Detector = {
      key: "platform_health",
      enabled: true,
      opens: "incident",
      params: { platformIntervalSeconds: 30, platformBadRounds: 3, platformSlowMs: 1000, diskWriteHighMs: 100, diskWriteHighSeconds: 120, diskWriteCriticalMs: 1000, diskWriteCriticalSeconds: 60 },
    };
    const zh = detectorHow(d, uiZh.notify);
    expect(zh).toContain("Station 每 30 秒从自己那台往外看一遍");
    expect(zh).toContain("连着 3 轮不答或慢过 1 秒");
    expect(zh).toContain("平时快的盘过 100 毫秒、满 2 分钟，所有的盘过 1 秒、满 1 分钟");
    expect(detectorHow(d, uiJa.notify)).toContain("100 ミリ秒 を超えて 2 分");
  });
});
