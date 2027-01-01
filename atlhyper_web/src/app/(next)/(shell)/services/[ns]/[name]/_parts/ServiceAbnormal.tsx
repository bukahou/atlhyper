"use client";

/** 「不正常的指标」：引擎按基线判出的异常（后端给指标名、单位、现在的值与平时的值）。没有异常时不占地方 */
import { useState } from "react";
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Card } from "@/ui/primitives/layout";
import { Dot } from "@/ui/primitives/basic";
import { metricValueText, usualRangeText } from "@/ui/services/usual-range";

export function ServiceAbnormal({ items, ranges }: { items: ServiceDetailView["abnormal"]; ranges: ServiceDetailView["ranges"] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const a = s.detail.abnormal;
  const fmt = (unit: string, v: number) => metricValueText(unit, v, s.units);
  if (items.length === 0) return null;
  return (
    <Card title={a.title} aside={<span>{a.aside}</span>} className="c12">
      {items.map((m) => {
        const r = ranges.find((x) => x.metric === m.metric);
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
    </Card>
  );
}

/** 三张图上画着平时的范围的几项（引擎的指标名） */
const ON_CHARTS = ["apm_rps", "apm_error_rate", "apm_p99_latency"];

/** 图上没画、也没列在「不正常的指标」里的，平时在什么范围：平时只有一个链接，点开看 */
export function UsualRanges({ items, ranges, onCharts }: { items: ServiceDetailView["abnormal"]; ranges: ServiceDetailView["ranges"]; /** 三张图画出来了 */ onCharts: boolean }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const a = s.detail.abnormal;
  const [open, setOpen] = useState(false);
  const rest = ranges.filter((r) => !items.some((m) => m.metric === r.metric) && !(onCharts && ON_CHARTS.includes(r.metric)));
  if (rest.length === 0) return null;
  return (
    <div className="usual-rest">
      <button type="button" className="ed-link" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        {open ? a.rangesHide : fill(a.rangesShow, { n: rest.length })}
      </button>
      {open && (
        <dl className="usual">
          {rest.map((r) => (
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
    </div>
  );
}
