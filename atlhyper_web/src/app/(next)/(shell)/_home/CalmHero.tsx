"use client";

/**
 * 平时最上面那一块：现在有没有出事、看着多少东西，右边三个数；提问框（children）紧跟着。
 * 哪一种说法（没有出事 / 还在学 / 读不到 / 失联 / 监控断了）由后端定；最新的一次没取到时不再照旧说没有出事。
 */
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { notFetched, viewErrorCode } from "@/lib/view-error";
import { useConnectionStore } from "@/store/connectionStore";
import { grouped, msText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot, Skeleton } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { useSignalStale } from "@/ui/states/Stale";

export function CalmHero({ query, children }: { query: UseQueryResult<OverviewBrief>; children?: ReactNode }) {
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
        {children}
      </section>
    );
  }
  const cut = down || query.isError || notFetched(query);
  return (
    <section className="card c12 g-calm" data-state={cut ? "cut" : b.pill}>
      <div className="g-calm-top">
        <div>
          <h1>
            <Dot tone={cut ? "warn" : b.tone} />
            <span>{cut ? h.cut.title : text(b.title)}</span>
          </h1>
          <p className="g-calm-p">{cut ? fill(h.cut.then, { at: shortDateTime(b.generatedAt, now) }) : b.body.map(text).join(t.ui.join.sentence)}</p>
          {b.unavailable.length > 0 && <p className="mut2 sm">{fill(h.partial, { parts: b.unavailable.map((x) => h.parts[x] ?? x).join(t.ui.join.list) })}</p>}
        </div>
        <Numbers kpis={b.calm.kpis} />
      </div>
      {children}
    </section>
  );
}

function Numbers({ kpis }: { kpis: BriefKPI[] }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const old = useSignalStale("slo");
  const noTelemetry = useNoTelemetry();
  const shown = (k: BriefKPI) => {
    if (k.value === null) return "—";
    if (k.unit === "rps") return rpsText(k.value, t.ui.services.units.perSec);
    if (k.unit === "ms") return msText(k.value, t.ui.services.units);
    return grouped(k.value);
  };
  return (
    <dl className="g-nums">
      {kpis.map((k) => (
        <div key={k.key} className={old ? "is-stale" : undefined}>
          <dt>{h.kpi[k.key]}</dt>
          <dd className={k.tone === "ok" ? undefined : k.tone}>
            <strong className={old ? "stale-body" : undefined}>{shown(k)}</strong>
            <small>{noTelemetry ? t.ui.states.noTelemetryShort : (old ?? text(k.note))}</small>
          </dd>
        </div>
      ))}
    </dl>
  );
}
