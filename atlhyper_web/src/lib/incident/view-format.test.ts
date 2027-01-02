import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { describe, expect, it } from "vitest";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { podReasonsJa, podReasonsZh } from "@/i18n/locales/pod-reasons";
import type { components } from "@/types/api.gen";
import type { IncidentImpact, IncidentSignal } from "@/types/incident-view";
import {
  evidenceTone,
  fillTemplate,
  headlineSentence,
  type IncidentVerdict,
  impactItems,
  signalReasonText,
  verdictMetaParts,
  impactLine,
  memberRebuiltNote,
  memberStatusText,
  peakText,
} from "./view-format";

type DetectorReason = NonNullable<components["schemas"]["DetectorParams"]["reasons"]>[number];

const NO_IMPACT: IncidentImpact = { desiredReplicas: null, availableReplicas: null, restartedPods: null, restartsTotal: null, restartWindowSeconds: 86400 };
const ALL_SIGNALS: IncidentSignal[] = [
  "container_crash", "workload_unavailable", "k8s_event", "restarts", "not_ready", "resource",
  "node_pressure", "apm_errors", "apm_latency", "log_errors", "log_warnings", "request_drop", "alert_condition", "runtime", "job_failed", "rollout_stuck", "other",
];


describe("fillTemplate", () => {
  it("替换全部占位，数字转成字符串", () => {
    expect(fillTemplate("{a} / {b} / {a}", { a: 1, b: "x" })).toBe("1 / x / 1");
  });

  it("没提供的占位原样保留，方便发现漏填", () => {
    expect(fillTemplate("{a} {missing}", { a: "ok" })).toBe("ok {missing}");
  });
});

describe("signalReasonText", () => {
  it("Job 失败的原因写成话，没列到的写通用说法（不露原码）", () => {
    const jobReasons = zhIncidentDetail.jobFailureReasons;
    expect(signalReasonText("job_failed", "BackoffLimitExceeded", { jobReasons })).toBe("重试次数用完");
    expect(signalReasonText("job_failed", "SomethingNew", { jobReasons, otherReason: zhIncidentDetail.otherReason })).toBe("其他原因");
    expect(Object.keys(jaIncidentDetail.jobFailureReasons).sort()).toEqual(Object.keys(jobReasons).sort());
  });

  it("工作负载不可用的取值是百分比整数，补上 %", () => {
    expect(signalReasonText("workload_unavailable", "67")).toBe("67%");
  });

  it("告警条件的取值是指标键，换成指标名；没有对应的名字时原样", () => {
    expect(signalReasonText("alert_condition", "pod.memory_limit_pct", { conditionMetrics: { "pod.memory_limit_pct": "内存占上限的比例" } })).toBe("内存占上限的比例");
    expect(signalReasonText("alert_condition", "pod.new_metric", {})).toBe("pod.new_metric");
  });

  it("其余信号原样；空串仍是空串", () => {
    expect(signalReasonText("container_crash", "OOMKilled")).toBe("OOMKilled");
    expect(signalReasonText("workload_unavailable", "")).toBe("");
  });

  it("容器异常的原因与 K8s 事件的原因写成话（与资源页同一份）；K8s 事件没列到的原样（K8s 自己的叫法）", () => {
    const texts = { podReasons: podReasonsZh, eventReasons: { BackOff: "等待重启（退避）" }, otherReason: zhIncidentDetail.otherReason };
    expect(signalReasonText("container_crash", "CrashLoopBackOff", texts)).toBe("反复被终止");
    expect(signalReasonText("container_crash", "OOMKilled", texts)).toBe("内存超限被终止");
    expect(signalReasonText("k8s_event", "BackOff", texts)).toBe("等待重启（退避）");
    expect(signalReasonText("k8s_event", "SomethingNew", texts)).toBe("SomethingNew");
    // 别的信号不拿这两张表翻
    expect(signalReasonText("workload_unavailable", "67", texts)).toBe("67%");
  });

  it("容器没就绪的原因（Pod 正在被删除）与容器异常同一张表", () => {
    const texts = { podReasons: podReasonsZh };
    expect(signalReasonText("not_ready", "Terminating", texts)).toBe("Pod 正在被删除");
    expect(signalReasonText("container_crash", "Terminating", texts)).toBe("Pod 正在被删除");
    expect(signalReasonText("not_ready", "SomethingNew", { ...texts, otherReason: zhIncidentDetail.otherReason })).toBe("其他原因");
  });

  // 检测会给的每个原因码（规格 DetectorParams.reasons 的枚举，少列一个 tsc 报错）与 Pod 正在被删除：中日文都写成话，不露原码、不落到通用说法；
  // 没登记的码写通用说法；已登记的说法不变（阳性对照）
  const DETECTOR_CODES: Record<DetectorReason, true> = {
    CrashLoopBackOff: true, OOMKilled: true, ImagePullBackOff: true, ErrImagePull: true, CreateContainerConfigError: true, RecentCrash: true, NotReady: true,
  };
  it("检测给的每个原因码在各出口都写成话", () => {
    const codes = [...Object.keys(DETECTOR_CODES), "Terminating"];
    for (const [podReasons, detail] of [[podReasonsZh, zhIncidentDetail], [podReasonsJa, jaIncidentDetail]] as const) {
      const texts = { podReasons, otherReason: detail.otherReason };
      for (const code of codes) {
        for (const signal of ["container_crash", "not_ready"] as const) {
          const words = signalReasonText(signal, code, texts);
          expect(words, code).not.toBe(code);
          expect(words, code).not.toBe(detail.otherReason);
          expect(words, code).not.toContain(code);
          const verdict: IncidentVerdict = { template: "single", affected: 1, total: 1, percent: null, signal, reason: code, memberNoun: "pod" };
          expect(headlineSentence({ verdict, subjectTypeLabel: "Pod", reasonTexts: texts }, detail), code).not.toContain(code);
        }
      }
      expect(signalReasonText("container_crash", "SomethingNew", texts)).toBe(detail.otherReason);
    }
    expect(signalReasonText("container_crash", "CrashLoopBackOff", { podReasons: podReasonsZh })).toBe("反复被终止");
    expect(zhIncidentDetail.otherReason).toBe("其他原因");
  });
});

describe("headlineSentence：原因写成话", () => {
  it("结论里的容器原因不出现 K8s 原值", () => {
    const verdict: IncidentVerdict = { template: "all_members", affected: 3, total: 3, percent: null, signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "pod" };
    expect(headlineSentence({ verdict, subjectTypeLabel: "Deployment", reasonTexts: { podReasons: podReasonsZh } }, zhIncidentDetail)).toBe("3 个 Pod 全部容器异常（反复被终止）。");
  });
});

describe("headlineSentence", () => {
  // 选哪一句、要不要补半句由后端判（aiops.VerdictOf 有表驱动测试），这里只核对「模板代码 → 文案」与填空
  const v = (over: Partial<IncidentVerdict>): IncidentVerdict => ({ template: "all_members", affected: 3, total: 3, percent: null, ...over });
  const say = (verdict: IncidentVerdict, texts = zhIncidentDetail) => headlineSentence({ verdict, subjectTypeLabel: "Deployment" }, texts);

  it("全部成员：N 个 Pod 全部 + 信号说法 + 原因码", () => {
    expect(say(v({ signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "pod" }))).toBe("3 个 Pod 全部容器异常（CrashLoopBackOff）。");
  });
  it("部分成员", () => {
    expect(say(v({ template: "some_members", affected: 1, signal: "container_crash", memberNoun: "pod" }))).toBe("3 个 Pod 中有 1 个容器异常。");
  });
  it("补半句：没有可用副本 / 不可用比例", () => {
    expect(say(v({ signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "pod", suffix: "no_available_replicas" }))).toBe(
      "3 个 Pod 全部容器异常（CrashLoopBackOff），Deployment 已无可用副本。",
    );
    expect(say(v({ template: "some_members", affected: 1, signal: "not_ready", memberNoun: "pod", suffix: "unavailable_percent", percent: 33 }))).not.toMatch(/\{\w+\}/);
  });
  it("工作负载不可用：按主体说", () => {
    expect(say(v({ template: "workload_unavailable", percent: 100 }))).toBe("Deployment 不可用 100%。");
    expect(say(v({ template: "workload_unavailable_no_percent" }))).toBe("Deployment 不可用。");
  });
  it("一个成员：按主体类型说", () => {
    expect(headlineSentence({ verdict: v({ template: "single", signal: "node_pressure", reason: "MemoryPressure", total: 1, affected: 1 }), subjectTypeLabel: "Node" }, zhIncidentDetail)).toBe(
      "Node：出现节点压力（MemoryPressure）。",
    );
  });
  it("不是工作负载的成员叫「成员」", () => {
    expect(say(v({ signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "member" }))).toBe("3 个成员全部容器异常（CrashLoopBackOff）。");
  });
  it("没有本地异常信号 / 改版前的事件", () => {
    expect(say(v({ template: "none" }))).toBe(zhIncidentDetail.headline.none);
    expect(say(v({ template: "legacy" }))).toBe(zhIncidentDetail.headline.legacy);
  });
  it("日文模板同样填满", () => {
    expect(say(v({ template: "some_members", affected: 2, signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "pod" }), jaIncidentDetail)).toBe(
      "3 個の Pod のうち 2 個でコンテナ異常（CrashLoopBackOff）。",
    );
  });
  it("每种信号在中日文里都有说法，句子里不留 {占位}", () => {
    for (const texts of [zhIncidentDetail, jaIncidentDetail]) {
      for (const signal of ALL_SIGNALS) {
        for (const template of ["single", "some_members"] as const) {
          expect(say(v({ template, signal, affected: 1 }), texts)).not.toMatch(/\{\w+\}/);
          expect(texts.signalName[signal]).toBeTruthy();
        }
      }
    }
  });
});

const engine = (peakRisk: number) => peakText({ riskBasis: "engine", peakRisk, source: "detected" }, "高", zhIncidentDetail);

describe("peakText", () => {
  it("引擎打分的写峰值风险；条件 / 自带检测开的事件写严重度、不写数", () => {
    expect(engine(89.6)).toBe("整起事件的峰值风险 90（满分 100）");
    expect(peakText({ riskBasis: "severity", peakRisk: 70, source: "condition" }, "高", zhIncidentDetail)).toBe("条件的严重度：高（这类事件按条件定级，不打风险分）");
    expect(peakText({ riskBasis: "severity", peakRisk: 70, source: "detector" }, "高", zhIncidentDetail)).toBe("自带检测的严重度：高（这类事件按检测定级，不打风险分）");
  });
});

describe("impactItems", () => {
  it("副本、重启、峰值风险都有", () => {
    expect(
      impactItems({ ...NO_IMPACT, desiredReplicas: 3, availableReplicas: 0, restartedPods: 2, restartsTotal: 18 }, engine(89.6), zhIncidentDetail),
    ).toEqual(["可用副本 0 / 3", "近 24 小时内重启过的成员 Pod 2 个（这些 Pod 起来以来共重启 18 次）", "整起事件的峰值风险 90（满分 100）"]);
  });

  it("为 null 的项不显示；副本数缺一项也不显示", () => {
    expect(impactItems({ ...NO_IMPACT, desiredReplicas: 3 }, engine(40), zhIncidentDetail)).toEqual([
      "整起事件的峰值风险 40（满分 100）",
    ]);
  });

  it("都很久没重启（后端给 null）时不写重启这一句；窗口按后端给的写", () => {
    expect(impactItems(NO_IMPACT, engine(10), zhIncidentDetail)).toEqual(["整起事件的峰值风险 10（满分 100）"]);
    expect(impactItems({ ...NO_IMPACT, restartedPods: 1, restartsTotal: 3, restartWindowSeconds: 6 * 3600 }, engine(10), jaIncidentDetail)).toContain(
      "直近 6 時間に再起動したメンバー Pod 1 個（これらの Pod の起動以来の再起動は計 3 回）",
    );
  });
});

describe("verdictMetaParts", () => {
  const startedAt = new Date(2026, 10, 15, 14, 53).toISOString();
  const escalatedAt = new Date(2026, 10, 15, 14, 58).toISOString();
  const lastActiveAt = new Date(2026, 10, 15, 16, 20).toISOString();

  const now = new Date(2026, 11, 1, 9, 0);
  const dur = incidentsZh.duration;

  // 日期与时长与列表、时间线同一种写法（shortDateTime、durationLabel）
  it("进行中：已持续 · 开始 · 升级 · 未复发", () => {
    expect(
      verdictMetaParts({ state: "incident", durationS: 12 * 60, activeSeconds: 12 * 60, episodes: 1, startedAt, lastActiveAt: startedAt, roundStartedAt: startedAt, roundFirstEpisode: 1, escalatedAt, recurrence: 0 }, zhIncidentDetail, dur, now),
    ).toEqual(["已持续 12 分钟", "11-15 14:53 开始", "11-15 14:58 升级", "未复发"]);
  });

  // 风险已回落、正在确认：不说「已持续」；还要等多久用后端给的秒数（前端不按 confirmAt 自己算）
  it("已回落，确认中：持续到回落 · 还要稳多久（后端给）", () => {
    const base = { state: "incident", durationS: 23 * 60, activeSeconds: 23 * 60, episodes: 1, startedAt, lastActiveAt: startedAt, roundStartedAt: startedAt, roundFirstEpisode: 1, escalatedAt, recurrence: 0 };
    expect(verdictMetaParts({ ...base, clearing: { remainingSeconds: 6 * 60 } }, zhIncidentDetail, dur, now)[0]).toBe("持续 23 分钟后风险回落，再稳 6 分钟进入恢复观察");
    // 阳性对照：没有 clearing 时照旧
    expect(verdictMetaParts({ ...base, clearing: null }, zhIncidentDetail, dur, now)[0]).toBe("已持续 23 分钟");
  });

  it("恢复观察 / 已关闭：时长已定下，说「持续了」；未升级；复发次数；复发过的时长是各段相加（不算中间恢复的时间）", () => {
    expect(
      verdictMetaParts({ state: "recovery", durationS: 95 * 60 + 40, activeSeconds: 75 * 60, episodes: 4, startedAt, lastActiveAt, roundStartedAt: startedAt, roundFirstEpisode: 1, escalatedAt: null, recurrence: 3 }, zhIncidentDetail, dur, now),
    ).toEqual(["持续了 1 小时 15 分钟（4 段相加）", "11-15 14:53 开始", "最后一段（第 4 段）11-15 16:20 开始", "未升级", "复发 3 次"]);
  });

  it("这一轮不止一段、又不是从事件开始起：写出这一轮从第几段到第几段、几点开始，最后一段照样写", () => {
    const roundStartedAt = new Date(2026, 10, 15, 15, 40).toISOString();
    const x = { state: "recovery", durationS: 95 * 60, activeSeconds: 60 * 60, episodes: 8, startedAt, lastActiveAt, roundStartedAt, roundFirstEpisode: 2, escalatedAt: null, recurrence: 7 };
    expect(verdictMetaParts(x, zhIncidentDetail, dur, now)).toEqual([
      "持续了 1 小时（8 段相加）", "11-15 14:53 开始", "这一轮（第 2–8 段）11-15 15:40 开始", "最后一段（第 8 段）11-15 16:20 开始", "未升级", "复发 7 次",
    ]);
    expect(verdictMetaParts(x, jaIncidentDetail, dur, now)[2]).toBe("この一連（第 2–8 区間）は 11-15 15:40 開始");
    // 这一轮只有最后一段：不重复写
    expect(verdictMetaParts({ ...x, roundStartedAt: lastActiveAt, roundFirstEpisode: 8 }, zhIncidentDetail, dur, now)).not.toContain("这一轮（第 8–8 段）11-15 16:20 开始");
    expect(verdictMetaParts({ ...x, roundStartedAt: lastActiveAt, roundFirstEpisode: 8 }, zhIncidentDetail, dur, now).filter((p) => p.startsWith("这一轮"))).toEqual([]);
  });
});

describe("evidenceTone / memberStatusTone", () => {
  it("每种信号都有色条；崩溃红色、资源橙色、K8s 事件灰色", () => {
    expect(evidenceTone("container_crash")).toBe("red");
    expect(evidenceTone("resource")).toBe("amber");
    expect(evidenceTone("k8s_event")).toBe("gray");
    for (const signal of ALL_SIGNALS) expect(["red", "amber", "gray"]).toContain(evidenceTone(signal));
  });

  it("没见过的信号按灰色", () => {
    expect(evidenceTone("future_signal" as IncidentSignal)).toBe("gray");
  });

});

describe("memberStatusText", () => {
  it("正在被删除的成员写成话（中日文），其余照 K8s 的叫法", () => {
    expect(memberStatusText("Terminating", zhIncidentDetail)).toBe("正在被删除");
    expect(memberStatusText("Terminating", jaIncidentDetail)).toBe("削除中");
    expect(memberStatusText("CrashLoopBackOff", zhIncidentDetail)).toBe("CrashLoopBackOff");
    expect(memberStatusText("Running", jaIncidentDetail)).toBe("Running");
  });
});

describe("headlineSentence：不可用比例的补充句", () => {
  it("部分不可用写比例（比例由后端给）", () => {
    expect(
      headlineSentence(
        { verdict: { template: "all_members", affected: 3, total: 3, percent: 67, signal: "container_crash", reason: "CrashLoopBackOff", memberNoun: "pod", suffix: "unavailable_percent" }, subjectTypeLabel: "Deployment" },
        zhIncidentDetail,
      ),
    ).toBe("3 个 Pod 全部容器异常（CrashLoopBackOff），Deployment 不可用 67%。");
  });
});

describe("impactLine", () => {
  it("现在的状态标明「现在」，与峰值风险分开", () => {
    expect(impactLine({ ...NO_IMPACT, desiredReplicas: 1, availableReplicas: 1, restartedPods: 1, restartsTotal: 3 }, engine(70), zhIncidentDetail)).toBe("整起事件的峰值风险 70（满分 100） · 现在：可用副本 1 / 1，近 24 小时内重启过的成员 Pod 1 个（这些 Pod 起来以来共重启 3 次）");
    expect(impactLine(NO_IMPACT, engine(40), zhIncidentDetail)).toBe("整起事件的峰值风险 40（满分 100）");
  });
});

describe("memberRebuiltNote", () => {
  const at = "2026-12-09T21:27:00Z";
  it("事件开始后新建的成员 Pod：写明之前的重启看不到、带创建时刻（中日文）", () => {
    expect(memberRebuiltNote({ createdAfterStart: true, createdAt: at }, zhIncidentDetail, () => "21:27")).toBe("事件开始后新建（21:27），之前的重启看不到");
    expect(memberRebuiltNote({ createdAfterStart: true, createdAt: at }, jaIncidentDetail, () => "21:27")).toBe(
      "インシデント開始後に作り直されています（21:27）。それ以前の再起動は見えません",
    );
  });
  it("事件开始前就在的、创建时刻不知道的不写", () => {
    expect(memberRebuiltNote({ createdAfterStart: false, createdAt: at }, zhIncidentDetail, () => "x")).toBeNull();
    expect(memberRebuiltNote({ createdAfterStart: true, createdAt: null }, zhIncidentDetail, () => "x")).toBeNull();
  });
});
