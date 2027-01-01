/**
 * 容量页的显示格式（纯函数）：后端给的种类、天数、核数、字节 → 句子与量条的位置。
 * 只管怎么写出来；什么算紧急、建议改成多少都由后端判好了。
 */
import type { CapacityForecast, ResourceUse } from "@/api/capacity";
import type { UiTranslations } from "@/types/i18n-ui";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import type { Tone } from "@/ui/primitives/basic";

type CapacityCopy = UiTranslations["capacity"];

export function forecastLabel(f: CapacityForecast, s: CapacityCopy): string {
  return fill(s.forecasts.kinds[f.kind], { name: f.subject.name, mount: f.mount });
}

/** 副标题：容量；满线不是 100% 的（节点系统盘）写明按多少算满 */
export function forecastSub(f: CapacityForecast, s: CapacityCopy): string {
  return fill(s.forecasts.subs[f.kind], { namespace: f.subject.namespace, capacity: formatBytes(f.capacityBytes, 0), full: f.fullPct });
}

/** K8s 报的是整块盘用量的那些卷：写在它们所在的那块盘上；那块盘没有自己的一项时，写在列着的这个卷上。没有为 null */
export function diskVolumesText(f: CapacityForecast, s: CapacityCopy, separator: string): string | null {
  const own = f.kind === "volume" ? `${f.subject.namespace}/${f.subject.name}` : "";
  const names = (f.diskVolumes ?? []).filter((v) => v !== own);
  const shared = names.length > 0 ? fill(s.forecasts.diskVolumes, { n: names.length, names: names.length > 4 ? `${names.slice(0, 4).join(separator)}…` : names.join(separator) }) : "";
  if (own === "" || !f.diskVolumes?.length) return shared || null;
  return [s.forecasts.wholeDisk, shared].filter(Boolean).join(" · ");
}

/** 多久用完：两个月以内按天说，再往后按月说 */
export function etaText(f: CapacityForecast, s: CapacityCopy): string {
  const e = s.forecasts.eta;
  switch (f.eta.state) {
    case "already":
      return e.already;
    case "never":
      return e.never;
    case "insufficient_data":
      return e.insufficient;
    case "after_jump":
      return e.afterJump;
  }
  const days = f.eta.days ?? 0;
  return days < 60 ? fill(e.days, { n: Math.max(1, Math.round(days)) }) : fill(e.months, { n: Math.round(days / 30) });
}

/** 标签：紧急 / 要处理 / 有余量 / 待观察（数据不够） */
export function forecastTag(f: CapacityForecast): { tone: Tone; key: "crit" | "warn" | "ok" | "insufficient" } {
  if (f.tone === "crit") return { tone: "crit", key: "crit" };
  if (f.tone === "warn") return { tone: "warn", key: "warn" };
  if (f.eta.state === "insufficient_data" || f.eta.state === "after_jump") return { tone: "", key: "insufficient" };
  return { tone: "", key: "ok" };
}

/** 为什么先不估（数据不够 / 刚跳上去）：一句话；估了的为 null */
export function etaReason(f: CapacityForecast, minDays: number, s: CapacityCopy): string | null {
  const r = s.forecasts.reason[f.eta.state];
  return r === undefined ? null : fill(r, { n: f.days, min: minDays });
}

/** 一次性的跳变（后端判好、不算进涨速）：「12-05 涨了 37.4 个百分点，之后又降了 36.4 个百分点（现在的读数） · 一次性的跳变，不算进涨速」；没有为 null */
export function jumpsText(f: CapacityForecast, s: CapacityCopy): string | null {
  if (f.jumps.length === 0) return null;
  const j = s.forecasts.jump;
  const parts = f.jumps.map((x) => {
    const pct = String(Math.abs(x.deltaPct));
    if (x.live) return fill(x.deltaPct > 0 ? j.liveUp : j.liveDown, { pct });
    return fill(x.deltaPct > 0 ? j.up : j.down, { day: x.day.slice(5), pct });
  });
  return `${parts.join(j.sep)} · ${s.forecasts.jumpsNote}`;
}

export function weeklyText(f: CapacityForecast, s: CapacityCopy): string {
  if (f.weeklyGrowthPct === null) return "—";
  return f.weeklyGrowthPct <= 0 ? s.forecasts.flat : fill(s.forecasts.weekly, { pct: f.weeklyGrowthPct.toFixed(1) });
}

/** 一项资源的量：CPU 写核数（去掉多余的 0），内存写字节 */
export function amountText(resource: "cpu" | "memory", v: number, s: CapacityCopy): string {
  if (resource === "cpu") return fill(s.rightsizing.cores, { n: String(Math.round(v * 100) / 100) });
  return formatBytes(v, v >= 1024 ** 3 ? 1 : 0);
}

/** 量条：底是上限（没写上限时取申请与实际里大的再留两成），蓝条是实际 P95，竖线是申请 */
export function resourceBar(u: ResourceUse): { usePct: number; reqPct: number | null; tone: Tone } {
  const base = u.limit ?? Math.max(u.request ?? 0, u.p95 ?? 0) * 1.25;
  const pct = (v: number | null) => (v === null || !(base > 0) ? null : Math.min(100, (v / base) * 100));
  const tone: Tone = u.verdict === "tight" ? "crit" : u.verdict === "under" ? "warn" : "";
  return { usePct: pct(u.p95) ?? 0, reqPct: pct(u.request), tone };
}
