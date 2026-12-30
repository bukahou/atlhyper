"use client";

/**
 * SLO 页「从外面看」：每个对外入口打开哪个地址、最近 24 小时每半小时的结果、最近一次的耗时花在哪、证书还有几天、标签。
 * 状态、状态条、证书与标签都由后端判；这里只按代码上色、按比例画耗时条。改探测要 slo.manage。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ProbeItem, ProbeList } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import type { UiTranslations } from "@/types/i18n-ui";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { probeSeriesQuery, probesQuery } from "@/queries/probes";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import { useUiRange, useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Btn, Dot, Tag, type Tone } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { ProbeConfigModal } from "./ProbeConfigModal";
import { InsideBlockedNote } from "./InsideBlockedNote";
import { ProbeFailureNote } from "./ProbeFailureNote";

const STATE_TONE: Record<string, Tone> = { ok: "ok", failing: "warn", down: "crit", unverified: "", inside_blocked: "", unknown: "" };
const TAG_TONE: Record<string, Tone> = { unreachable: "crit", failing: "warn", cert_expiring: "warn" };
const BAR_CLASS: Record<string, string | undefined> = { ok: undefined, partial: "warn", down: "crit", unverified: "unsure", none: "none" };

type ProbeTexts = UiTranslations["slo"]["probes"];
/** 标签悬停的说明（不用填数的那几个） */
const HINTS: Record<string, (p: ProbeTexts) => string> = { awaiting: (p) => p.awaitingHint, inside_blocked: (p) => p.inside.hint, confirmed_outside: (p) => p.inside.confirmedHint };

/** envGroup：只列这一组环境的入口；空串 = 全部。说不出是哪个环境的一直列着 */
export function ProbesCard({ envGroup }: { envGroup: string }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const query = useQuery({ ...probesQuery(clusterId), select: (d: ProbeList) => (envGroup ? { ...d, items: d.items.filter((it) => !it.envGroup || it.envGroup === envGroup) } : d) });
  // 改探测的弹窗：undefined = 没开；空串 = 从第一个入口开始；域名 = 直接改这个入口
  const [editing, setEditing] = useState<string>();
  // 点一行看那个域名的曲线（再点一次收起）
  const [picked, setPicked] = useState("");
  return (
    <Card title={p.title} aside={<span>{p.aside}</span>} className="c12">
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={p.empty}>
        {(d) => (
          <>
            {/* 后端说了为什么没有结果时写明缺什么，不只是每行「还没有结果」 */}
            {d.reason && (
              <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
                <Icon name="alert" />
                <span>{p.reasons[d.reason] ?? d.reason}</span>
              </p>
            )}
            <UnverifiedNote items={d.items.filter((it) => it.tag === "unverified")} onFill={setEditing} />
            <InsideBlockedNote hosts={d.items.filter((it) => it.tag === "inside_blocked").map((it) => it.host)} />
            <ProbesTable list={d} picked={picked} onPick={(h) => setPicked(picked === h ? "" : h)} />
          </>
        )}
      </QueryBlock>
      {picked && <ProbeSeriesChart host={picked} inside={query.data?.items.find((it) => it.host === picked)?.state === "inside_blocked"} />}
      <div className="chain-ft">
        <div className="legend">
          <span>
            <i className="g1" />
            {p.legend.dns}
          </span>
          <span>
            <i className="g2" />
            {p.legend.connect}
          </span>
          <span>
            <i className="g3" />
            {p.legend.tls}
          </span>
          <span>
            <i className="s1" />
            {p.legend.ttfb}
          </span>
        </div>
        <span className="end">{p.note}</span>
        {can("slo.manage") ? (
          <Btn small onClick={() => setEditing("")}>
            {p.edit}
          </Btn>
        ) : (
          <LockedAction need="slo.manage">{p.edit}</LockedAction>
        )}
      </div>
      {editing !== undefined && <ProbeConfigModal initialHost={editing} onClose={() => setEditing(undefined)} />}
    </Card>
  );
}

/** 有回应但不知道好不好的入口（后端判的）：说清为什么，能改探测的人点入口名直接去填检查地址 */
function UnverifiedNote({ items, onFill }: { items: ProbeItem[]; onFill: (host: string) => void }) {
  const { t } = useI18n();
  const u = t.ui.slo.probes.unverified;
  const can = useCan();
  if (items.length === 0) return null; // 一个都没有时没什么要说的（不是「没有数据」）
  return (
    <div style={{ margin: "0 16px 10px" }}>
      <p className="mnote">
        <Icon name="info" />
        <span>{fill(u.note, { n: items.length })}</span>
      </p>
      <div className="chips" style={{ marginTop: 6 }}>
        {items.map((it) => {
          const text = fill(u.entry, { host: it.host, path: it.path, code: it.last?.statusCode ?? "" });
          return can("slo.manage") ? (
            <Btn key={it.host} small title={fill(u.fill, { host: it.host })} onClick={() => onFill(it.host)}>
              {text}
            </Btn>
          ) : (
            <Tag key={it.host}>{text}</Tag>
          );
        })}
      </div>
    </div>
  );
}

/** 一个域名的探测曲线与下面那一行说明：同一份结果、同一段时间（后端按顶栏的时段定，自定义起止时用后端的默认） */
function ProbeSeriesChart({ host, inside }: { host: string; inside: boolean }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const span = useUiRangeSpan();
  const query = useQuery(probeSeriesQuery(clusterId, host, range.kind === "preset" ? range.preset : ""));
  const ms = (v: number) => msText(v, t.ui.services.units);
  const series = query.data;
  const points = (series?.points ?? []).filter((x) => x.count > 0).map((x) => ({ t: Date.parse(x.at), v: x.totalMs }));
  const windowText = series ? (p.windows[series.window] ?? series.window) : "";
  return (
    <ChartCard className="c12" title={fill(p.seriesTitle, { host })} sub={series && series.failed > 0 ? fill(p.seriesFailed, { window: windowText, n: series.failed }) : p.seriesSub}>
      <QueryBlock query={query} requireCluster>
        {() => <TimeChart span={range.kind === "preset" ? span : undefined} points={points} format={ms} label={p.seriesTitle.replace("{host}", host)} empty={p.noData} />}
      </QueryBlock>
      {series && <ProbeFailureNote series={series} inside={inside} />}
    </ChartCard>
  );
}

function ProbesTable({ list, picked, onPick }: { list: ProbeList; picked: string; onPick: (host: string) => void }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const units = t.ui.services.units;
  const ms = (v: number) => msText(v, units);
  // 耗时条按这一页里最慢的那个入口的总耗时为满格（纯显示上的比例）
  const slowest = Math.max(1, ...list.items.map((it) => it.last?.totalMs ?? 0));

  const phases = (it: ProbeItem) => {
    const last = it.last;
    if (!last) return <span className="mut2">{p.noData}</span>;
    if (last.errorType) {
      return <span className="hot">{p.errors[last.errorType] ?? last.errorType}</span>;
    }
    const ph = last.phasesMs;
    const parts = [ph.dns, ph.connect, ph.tls, ph.ttfb];
    return (
      <span className="sp">
        <span className="segtrack">
          <span
            className="segbar"
            style={{ width: `${Math.round((last.totalMs / slowest) * 100)}%` }}
            role="img"
            aria-label={fill(p.phasesAria, { dns: ms(ph.dns), connect: ms(ph.connect), tls: ms(ph.tls), ttfb: ms(ph.ttfb) })}
          >
            {parts.map((v, i) => (
              <u key={i} style={{ flex: v }} />
            ))}
          </span>
        </span>
        <em>{ms(last.totalMs)}</em>
      </span>
    );
  };

  const cert = (it: ProbeItem) => {
    if (it.cert) return <span className={`num${it.cert.expiring ? " hot" : ""}`}>{fill(p.days, { n: it.cert.daysLeft })}</span>;
    if (it.last?.scheme === "http") return <span className="mut2" title={p.noCertHTTPTitle}>{p.noCertHTTP}</span>;
    return <span className="mut2">{p.noCert}</span>;
  };

  // 选哪个标签由后端定；这里只按标签填数
  const tag = (it: ProbeItem) => {
    const code = it.last?.statusCode ?? "";
    // 3xx 只有在这个入口设成「2xx 和 3xx 都算」时才是 redirected（否则后端判成打不开）：写明它算通过
    const text =
      it.tag === "failing" ? fill(p.failures, { n: it.consecutiveFailures }) : it.tag === "redirected" ? fill(p.redirected, { code }) : (p.tags[it.tag] ?? it.tag);
    const hint =
      it.tag === "redirected" ? fill(p.redirectedHint, { code }) : it.tag === "unverified" ? fill(p.unverified.hint, { path: it.path, code }) : (HINTS[it.tag]?.(p) ?? undefined);
    return (
      <span title={hint}>
        <Tag tone={TAG_TONE[it.tag] ?? ""}>{text}</Tag>
      </span>
    );
  };

  return (
    <Table
      label={p.title}
      columns={[
        { key: "name", header: p.colEntry, width: "minmax(170px,1.2fr)" },
        { key: "path", header: p.colPath, width: "minmax(120px,0.9fr)" },
        { key: "bars", header: p.colBars, width: "minmax(140px,1.5fr)" },
        { key: "phases", header: p.colPhases, width: "minmax(170px,1.4fr)" },
        { key: "cert", header: p.colCert, width: "96px", align: "right" },
        { key: "tag", header: "", width: "minmax(96px,auto)", align: "right" },
      ]}
      rows={list.items.map((it) => ({
        key: it.host,
        onClick: () => onPick(it.host),
        cells: {
          name: (
            <span className="nm">
              <Dot tone={STATE_TONE[it.state] ?? ""} />
              <b>{it.host}</b>
              {it.host === picked && <span className="mut2"> ▾</span>}
            </span>
          ),
          path: <span className="mono mut">{fill(p.get, { path: it.path })}</span>,
          bars: (
            <span className="bars" role="img" aria-label={fill(p.barsAria, { host: it.host })}>
              {it.bars.map((b) => (
                <i key={b.from} className={BAR_CLASS[b.state]} title={new Date(b.from).toLocaleString()} />
              ))}
            </span>
          ),
          phases: phases(it),
          cert: cert(it),
          tag: tag(it),
        },
      }))}
    />
  );
}
