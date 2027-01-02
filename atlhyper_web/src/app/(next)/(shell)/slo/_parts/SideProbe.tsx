"use client";

/**
 * 右边「从外面打开」：现在打不打得开、最近 24 小时每半小时的结果、最近一次的耗时花在哪、证书还有几天、耗时的走势，改探测（要 slo.manage）。
 * 状态、状态条、证书与标签都由后端判；这里只按代码上色、按比例画。说不出好不好的两种在这里写明要人做什么。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { ProbeItem } from "@/api/probes";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { confirmProbeOutsideMutation, probeSeriesQuery } from "@/queries/probes";
import type { DomainSLOListResponseV2, DomainSLOV2 } from "@/types/slo";
import { TimeChart } from "@/ui/charts/TimeChart";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useCutToWeek, useUiRange, useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { ProbeTag } from "@/ui/slo/probe-tag";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ProbeFailureNote } from "./ProbeFailureNote";

const BAR_CLASS: Record<string, string | undefined> = { ok: undefined, partial: "warn", down: "crit", unverified: "unsure", none: "none" };
/** 有失败时走势先开着：下面那句写着最近一次没打开是谁回的 */
const failing = (it: ProbeItem | null) => it?.state === "down" || it?.state === "failing";

export function SideProbe({ domain: d, probes, onEdit }: { domain: DomainSLOV2; probes: DomainSLOListResponseV2["probes"]; onEdit: () => void }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const can = useCan();
  const [series, setSeries] = useState(() => failing(d.probe));
  const it = d.probe;
  return (
    <section className="slo-probe">
      <h3>
        {p.title}
        {it && <ProbeTag of={it} />}
        {it && <small className="mono">{fill(p.get, { path: it.path })}</small>}
      </h3>
      {probes.reason && (
        <p className="mnote warn">
          <Icon name="alert" />
          <span>{p.reasons[probes.reason] ?? probes.reason}</span>
        </p>
      )}
      {!it && <p className="sm mut2">{probes.unread ? (p.unread[probes.unread] ?? p.unread.failed) : p.notProbed}</p>}
      {it && <Now it={it} />}
      {it?.tag === "unverified" && <Hint text={fill(p.unverified.note, { path: it.path, code: it.last?.statusCode ?? "" })} />}
      {it?.tag === "inside_blocked" && <InsideBlocked host={it.host} />}
      <div className="row wrap">
        {it && <Btn small onClick={() => setSeries((v) => !v)} expanded={series}>{p.series}</Btn>}
        {(it || probes.unread) && (can("slo.manage") ? <Btn small onClick={onEdit}>{it?.tag === "unverified" ? p.unverified.fill : p.edit}</Btn> : <LockedAction need="slo.manage">{p.edit}</LockedAction>)}
      </div>
      {it && series && <Series it={it} />}
    </section>
  );
}

const Hint = ({ text }: { text: string }) => (
  <p className="mnote">
    <Icon name="info" />
    <span>{text}</span>
  </p>
);

/** 最近 24 小时的状态条、最近一次的耗时花在哪、证书 */
function Now({ it }: { it: ProbeItem }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const p = t.ui.slo.probes;
  const ms = (v: number) => msText(v, t.ui.services.units);
  const names = [p.legend.dns, p.legend.connect, p.legend.tls, p.legend.ttfb];
  const last = it.last;
  const ph = last?.phasesMs;
  const parts = ph ? [ph.dns, ph.connect, ph.tls, ph.ttfb] : [];
  return (
    <dl className="slo-facts">
        <dt>{p.colBars}</dt>
        <dd>
          <span className="bars" role="img" aria-label={fill(p.barsAria, { host: it.host })}>
            {it.bars.map((b) => <i key={b.from} className={BAR_CLASS[b.state]} title={shortDateTime(b.from, now)} />)}
          </span>
        </dd>
        <dt>{p.colPhases}</dt>
        <dd>
          {!last || !ph ? (
            <span className="mut2">{p.noData}</span>
          ) : last.errorType ? (
            <span className="over crit">{p.errors[last.errorType] ?? last.errorType}</span>
          ) : (
            <span className="sp">
              <span className="segtrack">
                <span className="segbar" role="img" aria-label={fill(p.phasesAria, { dns: ms(ph.dns), connect: ms(ph.connect), tls: ms(ph.tls), ttfb: ms(ph.ttfb) })}>
                  {parts.map((v, i) => <u key={i} style={{ flex: v }} title={`${names[i]} ${ms(v)}`} />)}
                </span>
              </span>
              <em>{ms(last.totalMs)}</em>
            </span>
          )}
        </dd>
        <dt>{p.colCert}</dt>
        <dd>
          {it.cert ? (
            <span className={it.cert.expiring ? "over warn" : undefined}>{fill(p.days, { n: it.cert.daysLeft })}</span>
          ) : last?.scheme === "http" ? (
            <span className="mut2" title={p.noCertHTTPTitle}>{p.noCertHTTP}</span>
          ) : (
            <span className="mut2">{p.noCert}</span>
          )}
        </dd>
    </dl>
  );
}

/** 从集群里面连不上、说不出外面打不打得开的网址（后端判的）：请人从外面打开试一次；能改探测的人点一下就记下，以后不再报 */
function InsideBlocked({ host }: { host: string }) {
  const { t } = useI18n();
  const x = t.ui.slo.probes.inside;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const confirm = useMutation(confirmProbeOutsideMutation());
  return (
    <>
      <Hint text={x.note} />
      {can("slo.manage") && (
        <div className="row wrap">
          <Btn small disabled={confirm.isPending} onClick={() => confirm.mutate({ host, clusterId, reachable: true })}>{x.confirm}</Btn>
        </div>
      )}
      {confirm.isError && <p className="hot">{x.failed}</p>}
    </>
  );
}

/** 耗时的走势与下面那一行说明：同一份结果、同一段时间（后端按顶栏的时段定，自定义起止时用后端的默认） */
function Series({ it }: { it: ProbeItem }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const span = useUiRangeSpan();
  const week = useCutToWeek();
  const query = useQuery(probeSeriesQuery(clusterId, it.host, range.kind === "preset" ? range.preset : ""));
  const series = query.data;
  const points = (series?.points ?? []).filter((x) => x.count > 0).map((x) => ({ t: Date.parse(x.at), v: x.totalMs }));
  const windowText = series ? (p.windows[series.window] ?? series.window) : "";
  return (
    <div>
      <p className="xs mut2">{p.seriesTitle} · {series && series.failed > 0 ? fill(p.seriesFailed, { window: windowText, n: series.failed }) : p.seriesSub}{week && `${t.ui.join.clause}${p.seriesWeek}`}</p>
      <QueryBlock query={query} requireCluster>
        {() => <TimeChart span={range.kind === "preset" ? span : undefined} points={points} format={(v) => msText(v, t.ui.services.units)} label={p.seriesTitle} empty={p.noData} />}
      </QueryBlock>
      {series && <ProbeFailureNote series={series} inside={it.state === "inside_blocked"} />}
    </div>
  );
}
