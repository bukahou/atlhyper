/**
 * 调用表一行的几句话：数以 basis 那一方的为准（后端给），被调方自己记的另一小格，对不上时按后端给的码取一句说法。
 * 只做显示上的拼接，⛔ 不在这里算对不对得上。
 */
import type { ServiceCall, ServiceCallsUnresolved } from "@/api/observe-services";
import type { servicesZh } from "@/i18n/locales/ui-services-zh";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

type CallsTexts = (typeof servicesZh)["detail"]["calls"];
type Units = { ms: string; s: string };

export interface CallFacts {
  /** 主数：错误率与 P95 */
  figures: string;
  /** 被调方自己记的那一小格；没有可写的时为 null */
  callee: string | null;
  /** 一句说明：对不上的说法，或依据是被调方；都没有时为 null */
  note: string | null;
}

export function callFacts(c: ServiceCall, k: CallsTexts, units: Units): CallFacts {
  const figures = fill(k.figures, { err: c.errorPct, p95: msText(c.p95Ms, units) });
  if (c.basis === "callee") return { figures, callee: null, note: k.basisCallee };
  let callee: string | null = null;
  if (c.calleeCalls === 0) callee = k.calleeNone;
  else if (c.calleeCalls !== null && c.calleeErrorPct !== null && c.calleeP95Ms !== null) {
    callee = fill(k.callee, { err: c.calleeErrorPct, p95: msText(c.calleeP95Ms, units) });
  } else if (c.type === "service") callee = k.calleeUntraced;
  const note = c.mismatch === "not_reached" || c.mismatch === "response_lost" ? k.mismatch[c.mismatch] : null;
  return { figures, callee, note };
}

/** 认不出的对端那一句；没有时为 null */
export function unresolvedText(u: ServiceCallsUnresolved, k: CallsTexts): string | null {
  if (u.peers <= 0) return null;
  return fill(k.unresolved, { peers: u.peers, calls: u.calls, err: u.errorPct });
}
