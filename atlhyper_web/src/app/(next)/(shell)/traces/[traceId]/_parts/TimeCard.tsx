"use client";

/** 时间花在哪：花得最多的是谁、主要是在等什么、最慢的一步；下面一条按服务分段（颜色同瀑布图） */
import type { TraceFlow } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import type { ShownIdentity } from "@/ui/identity/directory";
import { useIdentityTitle } from "@/ui/identity/ServiceName";

/** 占不到这么多的不单独标在图例里，合成一项 */
const SMALL_PCT = 1;

export function TimeCard({ flow, services }: { flow: TraceFlow; services: ShownIdentity[] }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const titleOf = useIdentityTitle();
  const parts = flow.services.map((s, i) => ({ ...s, who: services[i], key: `${s.namespace}/${s.name}/${s.environment}` }));
  const [top] = parts;
  const slowest = flow.steps.find((s) => s.slowest);
  const small = parts.filter((p) => p.pct < SMALL_PCT);
  if (!top) return null;
  const line = [
    fill(d.mostly[top.mostly], { service: top.who.short, pct: top.pct }),
    slowest && fill(d.slowestStep, { step: slowest.text, ms: msText(slowest.durationMs, t.ui.services.units) }),
  ].filter(Boolean).join(t.ui.join.clause) + t.ui.join.stop;
  return (
    <section className="card pad">
      <h2 className="card-t">{d.time}</h2>
      <p className="mut sm">{line}</p>
      <div className="time-bar">
        {parts.map((p) => <u key={p.key} className={`hue${p.who.color}`} style={{ flexGrow: Math.max(p.ms, 0.01) }} title={`${titleOf(p.who)}\n${p.pct}%`} />)}
      </div>
      <div className="time-legend">
        {parts.filter((p) => p.pct >= SMALL_PCT).map((p) => (
          <span key={p.key} title={titleOf(p.who)}>
            <i className={`hue${p.who.color}`} />
            {p.who.short} <b>{p.pct}%</b>
          </span>
        ))}
        {small.length > 0 && <span className="mut2">{fill(d.smallParts, { n: small.length })}</span>}
      </div>
    </section>
  );
}
