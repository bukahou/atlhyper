"use client";

/**
 * 概览「不正常的指标」与「平时的范围」：引擎按基线判出的异常（后端给指标名、单位、现在的值与平时的值），
 * 以及每项有基线的指标平时的范围（后端按引擎判异常的同一个阈值算好；还在学习的标出来）。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Card } from "@/ui/primitives/layout";
import { Dot } from "@/ui/primitives/basic";
import { metricValueText, usualRangeText } from "@/ui/services/usual-range";

export function ServiceAbnormal({ items, ranges }: { items: ServiceDetailView["abnormal"]; ranges: ServiceDetailView["ranges"] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const a = s.detail.abnormal;
  const fmt = (unit: string, v: number) => metricValueText(unit, v, s.units);
  const rangeOf = (metric: string) => ranges.find((r) => r.metric === metric);
  const abnormal = new Set(items.map((m) => m.metric));
  const usual = ranges.filter((r) => !abnormal.has(r.metric));
  return (
    <Card title={a.title} aside={<span>{a.aside}</span>} className="c12" pad>
      {items.length === 0 && <p className="sm mut2">{a.none}</p>}
      <div>
        {items.map((m) => {
          const r = rangeOf(m.metric);
          return (
            <div key={m.metric} className="inc">
              <Dot tone="warn" />
              <b>{a.metrics[m.metric] ?? m.metric}</b>
              <span>
                {fill(a.line, { now: fmt(m.unit, m.current), usual: fmt(m.unit, m.baseline) })}
                {r && <span className="mut2"> · {usualRangeText(r, a, s.units)}</span>}
              </span>
            </div>
          );
        })}
      </div>
      {usual.length > 0 && (
        <>
          <div className="mut2 xs">{a.rangesTitle}</div>
          <div>
            {usual.map((r) => (
              <div key={r.metric} className="inc">
                <Dot tone="" />
                <b>{a.metrics[r.metric] ?? r.metric}</b>
                <span>
                  {usualRangeText(r, a, s.units)}
                  {r.learning && <span className="mut2"> · {fill(a.learning, { n: r.samples, of: r.learnAfter })}</span>}
                </span>
              </div>
            ))}
          </div>
        </>
      )}
    </Card>
  );
}
