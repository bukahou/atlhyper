"use client";

/**
 * 平时最上面那一块：现在有没有出事、看着多少东西、四个数，右边是对外 P95 最近 1 小时。
 * 哪一种说法（没有出事 / 还在学 / 读不到 / 失联 / 监控断了）由后端定；最新的一次没取到时不再照旧说没有出事。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { notFetched, viewErrorCode } from "@/lib/view-error";
import { useConnectionStore } from "@/store/connectionStore";
import { TimeChart } from "@/ui/charts/TimeChart";
import { grouped, msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { windowText } from "@/ui/format/window";
import { useNow } from "@/ui/hooks/useNow";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot, Skeleton } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { useSignalStale } from "@/ui/states/Stale";

type Calm = NonNullable<OverviewBrief["calm"]>;

export function CalmHero({ query }: { query: UseQueryResult<OverviewBrief> }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const now = useNow(60_000);
  const down = useConnectionStore((st) => st.down);
  const b = query.data;
  if (!b?.calm) {
    return (
      <section className="card c12">
        <div className="card-bd">{query.isPending ? <Skeleton width="60%" /> : !down && viewErrorCode(query.error) === "no_snapshot" ? h.unavailable : <LoadFailed query={query} line what={h.loadFailed} />}</div>
      </section>
    );
  }
  const cut = down || query.isError || notFetched(query);
  return (
    <section className="card c12 g-calm" data-state={cut ? "cut" : b.pill}>
      <div>
        <h1>
          <Dot tone={cut ? "warn" : b.tone} />
          <span>{cut ? h.cut.title : text(b.title)}</span>
        </h1>
        <p className="g-calm-p">{cut ? fill(h.cut.then, { at: shortDateTime(b.generatedAt, now) }) : b.body.map(text).join(t.ui.join.sentence)}</p>
        <Numbers kpis={b.calm.kpis} />
        <p className="g-src">
          {fill(h.generated, { time: shortDateTime(b.generatedAt, now) })}
          {b.basis.length > 0 && ` · ${h.basisLead} ${b.basis.map((x) => h.basis[x] ?? x).join(t.ui.join.list)}`}
          {b.unavailable.length > 0 && ` · ${fill(h.partial, { parts: b.unavailable.map((x) => h.parts[x] ?? x).join(t.ui.join.list) })}`}
        </p>
      </div>
      <Curve calm={b.calm} />
    </section>
  );
}

function Numbers({ kpis }: { kpis: BriefKPI[] }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const stale = { slo: useSignalStale("slo"), node: useSignalStale("metrics") };
  const noTelemetry = useNoTelemetry();
  const shown = (k: BriefKPI) => {
    if (k.value === null) return "—";
    if (k.unit === "rps") return rpsText(k.value, t.ui.services.units.perSec);
    if (k.unit === "ms") return msText(k.value, t.ui.services.units);
    return k.unit === "count" ? grouped(k.value) : `${h.of[k.of] ?? ""} ${Math.round(k.value)}%`;
  };
  return (
    <dl className="g-nums">
      {kpis.map((k) => {
        const old = k.key === "node" ? stale.node : stale.slo;
        return (
          <div key={k.key} className={old ? "is-stale" : undefined}>
            <dt>{h.kpi[k.key]}</dt>
            <dd className={k.tone === "ok" ? undefined : k.tone}>
              <strong className={old ? "stale-body" : undefined}>{shown(k)}</strong>
              <small>{noTelemetry ? t.ui.states.noTelemetryShort : (old ?? text(k.note))}</small>
            </dd>
          </div>
        );
      })}
    </dl>
  );
}

function Curve({ calm }: { calm: Calm }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const noTelemetry = useNoTelemetry();
  const c = calm.curve;
  const value = calm.kpis.find((k) => k.key === "p95")?.value ?? null;
  const ms = (v: number) => msText(v, t.ui.services.units);
  const window = windowText(c.window, h.win);
  const now = new Date(c.window.to);
  const points = c.p95Ms.flatMap((v, i) => (v === null ? [] : [{ t: Date.parse(c.minutes[i]), v }]));
  return (
    <div>
      <div className="g-fig-hd">
        <span>{h.p95.title} · {window}</span>
        {value !== null && <strong>{ms(value)}<small>{h.p95.now}</small></strong>}
      </div>
      <TimeChart
        span={{ from: Date.parse(c.window.from), to: Date.parse(c.window.to) }}
        points={points}
        format={ms}
        label={h.p95.title}
        band={c.usual ? { low: c.usual.lowMs, high: c.usual.highMs, label: h.p95.usual } : undefined}
        // 最近的一次写出来，再早的指着看（挤在一起会叠字）
        marks={c.releases.map((r, i) => {
          const label = fill(h.p95.release, { at: shortDateTime(r.at, now).slice(-5), name: r.name });
          return { t: Date.parse(r.at), label, text: i === 0 ? label : undefined };
        })}
        callout={c.peak ? { t: Date.parse(c.peak.at), v: c.peak.ms, text: fill(c.peak.back ? h.p95.back : h.p95.still, { v: ms(c.peak.ms), n: c.peak.minutes }) } : undefined}
        // 有现在的数、没有曲线：主控刚启动，曲线从启动后开始记
        empty={noTelemetry ? t.ui.states.noTelemetryShort : value !== null ? h.p95.filling : fill(h.p95.empty, { window })}
      />
    </div>
  );
}
