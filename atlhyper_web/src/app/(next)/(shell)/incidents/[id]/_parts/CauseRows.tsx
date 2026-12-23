"use client";

/**
 * 原因的两行：直接原因、根本原因，标签在左、句子在右，各写各的把握（窄屏上下排）。
 * 没查清的写还不确定与最可能的那一句（后端定查清没有）；两样合起来还差什么只写一次，另成一行
 */
import type { components } from "@/types/api.gen";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";

type Causes = components["schemas"]["InvestigationCauses"];

/** 超过这么多字用小一号的字，不成一大片粗体 */
export const LONG_CAUSE = 80;

export function CauseRows({ causes }: { causes: Causes }) {
  const { t } = useI18n();
  const w = t.ui.incidentPage.cause;
  return (
    <dl className="if-why">
      <dt>{w.direct}</dt>
      <Cause x={causes.direct} strong />
      <dt>{w.root}</dt>
      <Cause x={causes.root} />
      {causes.gap && (
        <>
          <dt>{w.gap}</dt>
          <dd className="sub">{causes.gap}</dd>
        </>
      )}
    </dl>
  );
}

function Cause({ x, strong = false }: { x: Causes["direct"]; strong?: boolean }) {
  const { t } = useI18n();
  const w = t.ui.incidentPage.cause;
  const conf = <Confidence value={x.confidence} low={!x.clear} />;
  if (!x.clear) {
    return (
      <dd className="sub">
        <b>{w.unclear}</b> {conf}
        {x.statement && <span className="if-line">{fill(w.likely, { s: x.statement })}</span>}
      </dd>
    );
  }
  return (
    <dd className={!strong ? "sub" : x.statement.length > LONG_CAUSE ? "long" : undefined}>
      {x.statement} {conf}
    </dd>
  );
}

/** 把握：细条加百分数 */
export function Confidence({ value, low }: { value: number; low: boolean }) {
  const { t } = useI18n();
  const pct = Math.round(value * 100);
  return (
    <span className={`if-conf${low ? " low" : ""}`}>
      <i><u style={{ width: `${pct}%` }} /></i>
      {fill(t.ui.incidents.investigation.confidence, { pct })}
    </span>
  );
}
