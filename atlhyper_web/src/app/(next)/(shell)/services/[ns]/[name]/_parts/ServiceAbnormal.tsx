"use client";

/**
 * 概览「不正常的指标」：引擎按基线判出的异常（后端给指标名、单位、现在的值与平时的值）。没有异常时只占一行。
 * 其余有基线的指标平时的范围（后端按引擎判异常的同一个阈值算好；还在学习的标出来）点开看。
 */
import { useState } from "react";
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
  const [open, setOpen] = useState(false);
  const fmt = (unit: string, v: number) => metricValueText(unit, v, s.units);
  const rangeOf = (metric: string) => ranges.find((r) => r.metric === metric);
  const abnormal = new Set(items.map((m) => m.metric));
  const usual = ranges.filter((r) => !abnormal.has(r.metric));
  const none = items.length === 0;
  return (
    <Card title={none ? undefined : a.title} aside={<span>{a.aside}</span>} className="c12">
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
      {(none || usual.length > 0) && (
        <div className={none ? "card-ln" : "card-ln more"}>
          {none && (
            <span>
              <Dot tone="ok" /> {a.none}
            </span>
          )}
          {usual.length > 0 && (
            <button type="button" className="ed-link" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
              {open ? a.rangesHide : fill(none ? a.rangesShow : a.rangesShowRest, { n: usual.length })}
            </button>
          )}
        </div>
      )}
      {open && (
        <dl className="usual">
          {usual.map((r) => (
            <div key={r.metric}>
              <dt>{a.metrics[r.metric] ?? r.metric}</dt>
              <dd>
                {usualRangeText(r, a, s.units)}
                {r.learning && ` · ${fill(a.learning, { n: r.samples, of: r.learnAfter })}`}
              </dd>
            </div>
          ))}
        </dl>
      )}
    </Card>
  );
}
