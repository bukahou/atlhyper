"use client";

/**
 * 概览「不正常的指标」：引擎按基线判出的异常（后端给指标名、单位、现在的值与平时的值）；没有时说没有。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Card } from "@/ui/primitives/layout";
import { Dot } from "@/ui/primitives/basic";

export function ServiceAbnormal({ items }: { items: ServiceDetailView["abnormal"] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const a = s.detail.abnormal;
  const fmt = (unit: string, v: number) =>
    unit === "pct" ? `${Number(v.toFixed(2))}%` : unit === "ms" ? msText(v, s.units) : unit === "rps" ? rpsText(v, s.units.perSec) : String(Math.round(v));
  return (
    <Card title={a.title} aside={<span>{a.aside}</span>} className="c12" pad>
      {items.length === 0 && <p className="sm mut2">{a.none}</p>}
      <div>
        {items.map((m) => (
          <div key={m.metric} className="inc">
            <Dot tone="warn" />
            <b>{a.metrics[m.metric] ?? m.metric}</b>
            <span>{fill(a.line, { now: fmt(m.unit, m.current), usual: fmt(m.unit, m.baseline) })}</span>
          </div>
        ))}
      </div>
    </Card>
  );
}
