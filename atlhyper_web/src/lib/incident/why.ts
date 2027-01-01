/**
 * 「为什么」那一栏写什么（纯函数）：大字写直接原因，下面写再往前；没查清的写最可能的，还差什么打问号。
 * 查清没有、各条依据说的是哪个对象都由后端给
 */
import type { IncidentChain, IncidentInvestigation, InvestigationPoint } from "@/api/aiops";
import type { glanceZh } from "@/i18n/locales/ui-glance-zh";
import { fill } from "@/lib/format/template";

type WhyCopy = (typeof glanceZh)["why"];
type Findings = IncidentInvestigation["findings"];

/** 不确定的最多列几条 */
const OPEN_MAX = 3;

export function whyOf(inv: Pick<IncidentInvestigation, "findings" | "conclusion" | "structured">, copy: WhyCopy): { lead: string; further: string } {
  const f = inv.findings;
  const c = f.causes;
  if (!c) {
    const cause = f.rootCause.statement || f.summary;
    return { lead: inv.conclusion === "unclear" ? (cause ? fill(copy.likely, { s: cause }) : copy.unknown) : cause, further: "" };
  }
  const { direct, root } = c;
  // 直接原因没说出来的，用根本原因当大字
  if (!direct.statement) return { lead: !root.statement ? copy.unknown : root.clear ? root.statement : fill(copy.likely, { s: root.statement }), further: "" };
  const lead = direct.clear ? direct.statement : fill(copy.likely, { s: direct.statement });
  if (!root.statement || root.statement === direct.statement) return { lead, further: "" };
  return { lead, further: fill(root.clear ? copy.further : copy.furtherLikely, { s: root.statement }) };
}

/** 依据：证实了的（说的是哪一处的，带上那一处），与还不确定的（还差什么排第一） */
export function basisOf(f: Findings, chain: Pick<IncidentChain, "lanes"> | undefined): { known: { point: InvestigationPoint; lane: string }[]; open: InvestigationPoint[] } {
  const lanes = new Map((chain?.lanes ?? []).filter((l) => l.metric).map((l) => [l.entity.key, l.key]));
  const known = f.confirmed.map((point) => ({ point, lane: lanes.get(point.entityKey ?? "") ?? "" }));
  const gap = f.causes?.gap ? [{ statement: f.causes.gap, basis: "" }] : [];
  const open = [...gap, ...f.open.filter((p) => p.statement !== f.causes?.gap)].slice(0, OPEN_MAX);
  return { known, open };
}
