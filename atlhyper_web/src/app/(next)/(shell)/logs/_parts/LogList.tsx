"use client";

/**
 * 日志正文（要 logs.read）：最新的在上面，点一行展开看服务、在哪个 Pod、来源、所在请求与字段；「加载更早的」按后端给的下一页往前翻（到上限为止）。
 * 展开一行或往前翻时列表暂停刷新（时间窗按后端给的起止固定住），顶上写明并给「回到最新」。
 * 没有看容器日志的权限（pod.logs.read）时后端不给它们，这里写明另有几条、要什么权限。
 * 暂停时显示的还是上一组条件的占位结果（waiting）：不显示它，先显示加载中，等这组条件的结果回来。
 */
import type { IdentityLookup } from "@/ui/identity/directory";
import { useIdentity } from "@/ui/identity/useIdentity";
import { ServiceName } from "@/ui/identity/ServiceName";
import { useState, type CSSProperties } from "react";
import { rowTime } from "@/ui/format/time";
import type { InfiniteData, UseInfiniteQueryResult } from "@tanstack/react-query";
import type { LogEntry, LogQueryResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { fill } from "@/ui/format/template";
import { grouped, msText } from "@/ui/format/number";
import { Btn, Skeleton, Tag } from "@/ui/primitives/basic";
import { containerLogsNote, listHint, rowTimes } from "@/ui/logs/list-hint";
import { logLevelTone } from "@/ui/logs/log-level";
import { logEnvironment, logNamespace, logOrigin, logSource } from "@/ui/logs/log-source";
import { Kv } from "@/ui/primitives/layout";
import { Locked, NeedText } from "@/ui/states/Locked";
import type { UiRange } from "@/ui/hooks/useUiRange";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 正文里已经写着路径的不再写一遍 */
const pathToAdd = (e: LogEntry) => (e.request?.path && !e.body.includes(e.request.path) ? e.request.path : "");

function Row({ e, open, onToggle, withDate }: { e: LogEntry; open: boolean; onToggle: () => void; withDate: boolean }) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const times = rowTimes(e.timestamp);
  const attrs = Object.entries(e.attributes ?? {});
  return (
    <>
      <button type="button" className={`logrow lv-${e.level}${open ? " open" : ""}${withDate ? " dated" : ""}`} onClick={onToggle} aria-expanded={open} style={{ width: "100%", textAlign: "left" }}>
        <i role="img" aria-label={s.levels[e.level] ?? e.severity} title={s.levels[e.level] ?? e.severity} />
        <span className="num">{rowTime(e.timestamp, withDate, true)}</span>
        {e.serviceName ? <ServiceName name={e.serviceName} namespace={logNamespace(e)} environment={logEnvironment(e)} small /> : <span className="mono mut">{logSource(e)}</span>}
        <code>{e.body}{pathToAdd(e) && <small> {pathToAdd(e)}</small>}</code>
        <span className={`req${e.request?.failed ? " crit" : ""}`}>{e.request && [e.request.method, e.request.status].filter(Boolean).join(" ")}</span>
        <span className="took">{e.request?.durationMs != null && msText(e.request.durationMs, t.ui.services.units)}</span>
      </button>
      {open && (
        <div className="logdetail">
          <Kv
            rows={[
              [s.fields.time, <span key="t" className="mono">{times.local}</span>],
              [s.fields.timeUtc, <span key="u" className="mono mut2">{times.utc}</span>],
              [s.fields.level, <Tag key="l" tone={logLevelTone(e.level)}>{s.levels[e.level] ?? e.severity}</Tag>],
              [s.fields.service, <span key="s" className="mono">{e.serviceName || "—"}</span>],
              ...logOrigin(e).map(([field, value]): [string, React.ReactNode] => [s.fields[field], <span key={field} className="mono">{value}</span>]),
              [s.fields.scope, <span key="c" className="mono">{e.scopeName || "—"}</span>],
              [s.fields.trace, <span key="r" className="mono">{e.traceId || "—"}</span>],
              ...(attrs.length > 0 ? ([[s.fields.attributes, <span key="a" className="mono">{attrs.map(([k, v]) => `${k}=${v}`).join(" · ")}</span>]] as [string, React.ReactNode][]) : []),
            ]}
          />
          <div className="codeblk wrapblk">{e.body}</div>
        </div>
      )}
    </>
  );
}

/** 图标占几个字符的宽 */
const ICON_CHARS = 3;

/** 服务名（或 Pod 名）那一列给多宽（字符数）：放得下列出来的最长的那个，太长的到此为止、用省略号 */
const serviceColumn = (rows: LogEntry[], identityOf: IdentityLookup) => Math.min(36, Math.max(10, ...rows.map((e) => (e.serviceName ? identityOf({ name: e.serviceName, namespace: logNamespace(e), environment: logEnvironment(e) }).short.length + ICON_CHARS : logSource(e).length)))) + 1;

type Pages = InfiniteData<LogQueryResult, unknown>;

/**
 * paused：暂停时这段时间的终点（后端给的 window.to），实时时为 null。
 * waiting：点了暂停、这组条件的结果还没回来（列表里是上一组条件的占位结果，不显示）。
 * onPause：展开一行时先暂停（已暂停时不做什么）；onMore：往前翻一页（实时时先暂停再翻）；onResume：回到最新
 */
export function LogList({
  query,
  paused,
  waiting,
  onPause,
  onMore,
  onResume,
  withDate,
  onClearFilters,
  range,
  searching,
}: {
  query: UseInfiniteQueryResult<Pages>;
  /** 查的是哪段时间（等久了写明有多长） */
  range: UiRange;
  /** 正在按关键词搜 */
  searching: boolean;
  paused: string | null;
  waiting: boolean;
  onPause: () => void;
  onMore: () => void;
  onResume: () => void;
  withDate: boolean;
  /** 现在筛着时给 */
  onClearFilters?: () => void;
}) {
  const identityOf = useIdentity();
  const { t } = useI18n();
  const s = t.ui.logs;
  const can = useCan();
  const [open, setOpen] = useState<string | null>(null);
  if (!can("logs.read")) {
    return (
      <section className="card c9">
        <div className="card-bd" style={{ paddingTop: 16 }}>
          <Locked need="logs.read" />
        </div>
      </section>
    );
  }
  const pages = waiting ? [] : (query.data?.pages ?? []);
  const rows = pages.flatMap((p) => p.logs);
  const first = pages[0];
  const last = pages[pages.length - 1];
  const total = first?.total ?? 0;
  const unlisted = containerLogsNote(first?.containerLogs, searching, s.list);
  // 后端不再给下一页、而这段时间里还有更多：到了能翻的上限
  const capped = last !== undefined && last.nextOffset == null && rows.length < total;
  return (
    <section className={`card c9 loglist${rows.some((e) => e.request) ? "" : " plain"}`} style={{ "--svc": `${serviceColumn(rows, identityOf)}ch` } as CSSProperties}>
      <header className="card-hd">
        <h2>{s.list.title}</h2>
        <span>{listHint({ total, shown: rows.length, pausedTo: paused === null ? null : rowTime(paused, withDate) }, s.list)}</span>
      </header>
      {paused !== null && (
        <div className="card-bd row wrap">
          <span className="mut">{fill(s.list.paused, { to: rowTime(paused, withDate) })}</span>
          <Btn small onClick={() => { setOpen(null); onResume(); }}>{s.list.resume}</Btn>
        </div>
      )}
      {unlisted && (
        <div className="card-bd mut sm">
          <NeedText need="pod.logs.read" text={unlisted} values={{ n: grouped(first?.containerLogs ?? 0) }} />
        </div>
      )}
      {waiting ? (
        <div className="card-bd" aria-busy="true" aria-label={t.ui.states.loading}>
          <Skeleton width="40%" />
          <Skeleton width="100%" />
          <Skeleton width="80%" />
        </div>
      ) : (
        <QueryBlock signal="logs" query={query} range={range} requireCluster isEmpty={(d) => d.pages[0].logs.length === 0} empty={s.list.empty} onClearFilters={onClearFilters}>
          {() => (
            <>
              {rows.map((e, i) => {
                const key = `${e.timestamp}-${e.spanId}-${i}`;
                const toggle = () => {
                  if (open !== key) onPause();
                  setOpen(open === key ? null : key);
                };
                return <Row key={key} e={e} open={open === key} onToggle={toggle} withDate={withDate} />;
              })}
              {(query.hasNextPage || (paused === null && first?.nextOffset != null)) && (
                <div className="card-bd">
                  <Btn small onClick={onMore} disabled={query.isFetchingNextPage}>{s.list.more}</Btn>
                </div>
              )}
              {capped && <div className="card-bd mut2 sm">{fill(s.list.capped, { max: grouped(last.maxRows ?? rows.length) })}</div>}
            </>
          )}
        </QueryBlock>
      )}
    </section>
  );
}
