"use client";

/**
 * 回答里单独的一块：故障链用故障链图（窄版），曲线用时间折线图，建议按条列。数据就是后端随回答给的，这里只画。
 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import type { AnswerFigure as Figure } from "@/types/ai-chat";
import { useI18n } from "@/i18n/context";
import { ChainChart } from "@/ui/charts/ChainChart";
import { TimeChart } from "@/ui/charts/TimeChart";
import { formatBytes } from "@/lib/format";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { useChainLanes } from "@/ui/incidents/useChainLanes";
import { UiLink } from "@/ui/primitives/basic";
import { memberHref } from "@/ui/incidents/links";
import { paths } from "@/ui/paths";
import { Waterfall } from "@/ui/traces/Waterfall";

export function AnswerFigure({ figure }: { figure: Figure }) {
  const { t } = useI18n();
  const s = t.ui.ask.figure;
  const lanes = useChainLanes(true);
  const router = useRouter();
  const [span, setSpan] = useState("");
  if (figure.kind === "chain" && figure.chain) {
    const c = figure.chain;
    return (
      <figure className="fig">
        <figcaption>
          <b>{s.chain}</b>
          <UiLink href={paths.incident(c.incidentId)}>{s.openIncident}</UiLink>
        </figcaption>
        {c.lanes.length === 0 ? <div className="empty">{t.ui.incidents.chain.empty}</div> : <ChainChart compact rowH={40} lanes={lanes(c)} times={c.timestamps} label={s.chain} onSelect={(k) => router.push(paths.incident(c.incidentId, c.lanes[k].entity.key))} />}
      </figure>
    );
  }
  if (figure.kind === "advice" && figure.advice) {
    return (
      <section className="fig">
        <b className="sm">{s.advice}</b>
        <ol className="fig-advice">
          {figure.advice.map((a) => (
            <li key={a.action}>
              {a.action}
              {a.basis && <p className="sm mut">{fill(s.basis, { s: a.basis })}</p>}
              {a.unchecked && <p className="sm t-warn">{fill(s.unchecked, { s: a.unchecked })}</p>}
            </li>
          ))}
        </ol>
      </section>
    );
  }
  if (figure.kind === "trace" && figure.trace) {
    const tr = figure.trace;
    return (
      <figure className="fig">
        <figcaption>
          <b>{fill(s.trace, { n: tr.spanCount, d: msText(tr.durationMs, t.ui.services.units) })}</b>
          <UiLink href={paths.trace(tr.traceId)}>{s.openTrace}</UiLink>
        </figcaption>
        <Waterfall spans={tr.spans} totalMs={tr.durationMs} selected={span} onSelect={setSpan} />
      </figure>
    );
  }
  if (figure.kind === "series" && figure.series) {
    const x = figure.series;
    const name = s.metrics[x.metric] ?? x.metric;
    const href = memberHref(x.entity.kind, x.entity.namespace, x.entity.name, x.entity.host);
    const format = (v: number) => (x.unit === "percent" ? `${Math.round(v)}%` : x.unit === "bytes" ? formatBytes(v, 0) : msText(v, t.ui.services.units));
    return (
      <figure className="fig">
        <figcaption>
          <b>{fill(s.series, { name: x.entity.name, metric: name })}</b>
          {href && <UiLink href={href}>{s.open}</UiLink>}
        </figcaption>
        <TimeChart points={x.points.map((p) => ({ t: Date.parse(p.at), v: p.value }))} yMax={x.unit === "percent" ? 100 : undefined} format={format} label={name} empty={s.empty} />
      </figure>
    );
  }
  return null;
}
