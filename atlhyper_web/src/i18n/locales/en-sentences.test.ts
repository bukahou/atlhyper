/**
 * 由几段拼出来的英文句子，用页面上真正的拼法核对：语序、单复数、标点与空格。
 */
import { describe, expect, it } from "vitest";
import { headlineSentence, impactLine, verdictMetaParts } from "@/lib/incident/view-format";
import { expectedCause } from "@/lib/incident/expected";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { ago, spanText } from "@/ui/format/time";
import { windowText } from "@/ui/format/window";
import { changeText } from "@/ui/incidents/plan-text";
import { delayLabel, durationLabel } from "@/ui/incidents/format";
import { postmortemMarkdown } from "@/ui/incidents/postmortem-md";
import { usualRangeText } from "@/ui/services/usual-range";
import { collectionView } from "@/ui/states/collection";
import { en } from "./en";

const { detail } = en.aiops;
const { incidents, home, services, states, time, expected } = en.ui;
const now = new Date("2026-11-30T05:32:00Z");

describe("英文：时长与数字", () => {
  it("时长", () => {
    const texts = [45, 300, 3600 * 3, 4800, 86400, 86400 * 2 + 3600 * 3].map((s) => durationLabel(s, incidents.duration));
    expect(texts).toEqual(["45 s", "5 min", "3h", "1h 20m", "1 day", "2d 3h"]);
    expect([75, 4800].map((s) => delayLabel(s, incidents.chain.delay))).toEqual(["1m 15s", "1h 20m"]);
    expect(spanText(86400 * 3, time.span)).toBe("3 days");
    expect(ago("2026-11-30T05:31:20Z", now, time.ago)).toBe("40 s ago");
    expect(ago("2026-11-30T02:32:00Z", now, time.ago)).toBe("3h ago");
  });
  it("一段时间窗", () => {
    expect(fill(home.kpiWindow, { value: windowText({ minutes: 0 }, home.win), window: windowText({ minutes: 60 }, home.win) })).toBe("Value: current reading · chart: last 1 hour");
    expect(windowText({ minutes: 24 * 60 }, home.win)).toBe("last 24 hours");
    expect(windowText({ minutes: 7 * 1440 }, home.win)).toBe("last 7 days");
  });
  it("毫秒、每秒请求数、平时的范围", () => {
    expect(msText(3200, services.units)).toBe("3.2 s");
    expect(rpsText(0.004, services.units.perSec)).toBe("<0.1/s");
    expect(usualRangeText({ unit: "ms", low: 12, high: 80 }, services.detail.abnormal, services.units)).toBe("usual range 12 ms – 80 ms");
  });
});

describe("英文：「几个里的几个」", () => {
  it("名词跟总数走，动词跟前面那个数走", () => {
    const { codes } = en.ui.insight;
    expect(fill(codes["services.unhealthy"], { bad: 1, total: 5, worst: "checkout", status: "Slow" })).toBe("1 of 5 services has problems. Look at checkout first (Slow).");
    expect(fill(codes["slo.breaching"], { count: 1, total: 3, span: "7 days", host: "shop.example.com" })).toBe("1 of 3 public domains misses its SLO (window: 7 days). The worst is shop.example.com.");
    expect(fill(codes["infra.offline"], { offline: 2, total: 3 })).toBe("2 of 3 nodes are offline.");
  });
});

describe("英文：事件的结论", () => {
  const verdict = { signal: "container_crash", reason: "OOMKilled", affected: 2, total: 3, memberNoun: "pod", percent: 66 } as const;
  const sentence = (v: object) => headlineSentence({ verdict: { ...verdict, ...v } as never, subjectTypeLabel: "Deployment", reasonTexts: { podReasons: { OOMKilled: "OOM killed" } } }, detail);
  it("几个里的几个、全部、单独一个", () => {
    expect(sentence({ template: "some_members", suffix: "unavailable_percent" })).toBe("2 of 3 Pods: container crash (OOM killed); the Deployment is 66% unavailable.");
    expect(sentence({ template: "all_members", total: 1, suffix: "no_available_replicas" })).toBe("All Pods (1): container crash (OOM killed); the Deployment has no available replicas.");
    expect(sentence({ template: "single", reason: "" })).toBe("Deployment: container crash.");
  });
  it("影响数字与第一行后面的说明", () => {
    const impact = { desiredReplicas: 3, availableReplicas: 1, restartedPods: 1, restartsTotal: 4, restartWindowSeconds: 7200 };
    expect(impactLine(impact as never, "Peak risk 80 of 100", detail)).toBe("Peak risk 80 of 100 · Now: 1 of 3 replicas available, 1 member Pod restarted in the last 2h (4 restarts in total since they started)");
    const parts = verdictMetaParts({ state: "incident", durationS: 4800, activeSeconds: 4800, episodes: 1, startedAt: now.toISOString(), lastActiveAt: now.toISOString(), roundStartedAt: now.toISOString(), roundFirstEpisode: 1, escalatedAt: null, recurrence: 1 }, detail, incidents.duration, now);
    expect(parts[0]).toBe("Ongoing for 1h 20m");
    expect(parts.at(-1)).toBe("came back 1 time");
  });
});

describe("英文：方案、复盘、计划内的中断", () => {
  const target = { kind: "Deployment", namespace: "shop", name: "checkout" };
  it("改动的一句话", () => {
    const text = (c: object) => changeText({ target, container: "app", ...c } as never, incidents.plans.change);
    expect(text({ kind: "scale", replicas: 1 })).toBe("Scale shop/checkout to 1 replica");
    expect(text({ kind: "scale", replicas: 3 })).toBe("Scale shop/checkout to 3 replicas");
    expect(text({ kind: "set_resources", requests: { cpu: "500m" }, limits: { memory: "1Gi" } })).toBe("Set CPU request to 500m, memory limit to 1Gi for app in shop/checkout");
  });
  it("导出的复盘：冒号与括号用英文的", () => {
    const p = { incidentId: "inc-1", times: { detectSeconds: 60, notifySeconds: null, ackSeconds: null, recoverSeconds: null, lostClosedAt: now.toISOString() }, sections: { summary: "", impact: "", rootCause: "", recovery: "", improvements: [] }, actionItems: [{ text: "Raise the limit", ownerName: "alice" }], draftedBy: null };
    const md = postmortemMarkdown(p as never, { subject: "shop/checkout", severity: "High", started: "11-30 14:20", duration: (s) => durationLabel(s, incidents.duration), stamp: () => "15:00" }, incidents.postmortem);
    expect(md).toContain("- Detect: 1 min\n");
    expect(md).toContain("- Recover: — (Closed at 15:00 after losing contact; the actual recovery time is unknown)\n");
    expect(md).toContain("- [ ] Raise the limit (Owner: alice)");
  });
  it("原因放在句子中间：有名字与没有名字都读得通", () => {
    const active = (e: { kind: "rollout" | "window"; label: string }) => fill(expected.notice.active[e.kind], { cause: expectedCause(e as never, expected) });
    expect(active({ kind: "rollout", label: "checkout" })).toContain("Planned downtime: the release of checkout is in progress.");
    expect(active({ kind: "window", label: "" })).toBe("Planned downtime: a maintenance window is active, so problems now are expected.");
  });
});

describe("英文：几句接在一起", () => {
  it("没采到时，原因接在后面、中间空一格", () => {
    const v = collectionView({ state: "not_collected", reason: "agent_silent", lastSuccessAt: "" } as never, states.collection, () => "10:05");
    expect(v.empty).toBe("Not collected this round. The cluster may still have some. The Agent hasn’t reported for too long.");
  });
  it("演示数据的横幅", () => {
    const need = fill(states.lockedNeedSee, { level: "Viewer" });
    expect(fill(states.demoBanner, { need, hint: states.lockedAskAdmin })).toBe("This page shows demo data. You need Viewer access to see this. Ask an admin for access.");
  });
});
