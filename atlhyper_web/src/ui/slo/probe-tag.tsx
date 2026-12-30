"use client";

/** 从外面打开的结果那个标签：选哪一个由后端定，这里只按代码取文案、填数、上色 */
import type { ProbeItem } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/ui/format/template";
import { Tag, type Tone } from "@/ui/primitives/basic";

const TAG_TONE: Record<string, Tone> = { unreachable: "crit", failing: "warn", cert_expiring: "warn" };

/** 表里也要写出来的：打不开、刚失败、证书快到期，和要人去看一眼的两种 */
const IN_TABLE = new Set(["unreachable", "failing", "cert_expiring", "unverified", "inside_blocked"]);
export const probeNeedsAttention = (it: ProbeItem | null): it is ProbeItem => it !== null && IN_TABLE.has(it.tag);

type ProbeTexts = UiTranslations["slo"]["probes"];
const HINTS: Record<string, (p: ProbeTexts) => string> = { awaiting: (p) => p.awaitingHint, inside_blocked: (p) => p.inside.hint, confirmed_outside: (p) => p.inside.confirmedHint };

export function ProbeTag({ of: it }: { of: ProbeItem }) {
  const p = useI18n().t.ui.slo.probes;
  const code = it.last?.statusCode ?? "";
  // 3xx 只有在这个网址设成「2xx 和 3xx 都算」时才是 redirected（否则后端判成打不开）：写明它算通过
  const text = it.tag === "failing" ? fill(p.failures, { n: it.consecutiveFailures }) : it.tag === "redirected" ? fill(p.redirected, { code }) : (p.tags[it.tag] ?? it.tag);
  const hint = it.tag === "redirected" ? fill(p.redirectedHint, { code }) : it.tag === "unverified" ? fill(p.unverified.hint, { path: it.path, code }) : HINTS[it.tag]?.(p);
  return <Tag tone={TAG_TONE[it.tag] ?? ""} title={hint}>{text}</Tag>;
}
