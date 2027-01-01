"use client";

/** 从外面打开的结果那个标签：选哪一个由后端定，这里只按代码取文案、填数、上色 */
import type { ProbeItem } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/lib/format/template";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";

const TAG_TONE: Record<string, Tone> = { unreachable: "crit", failing: "warn", cert_expiring: "warn" };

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
