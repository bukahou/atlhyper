"use client";

/**
 * 总览下半部分：服务、对外入口、节点、日志、变更。都复用各页已有的接口与表格，只取前几行，标题旁链到那一页。
 * 每块标题旁写明自己的时间窗：长度与起止由各接口随数据给（window），这里只换成话（⛔ 不在这里另写一份）。
 */
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { changesQuery } from "@/queries/changes";
import { changesEmptyText } from "@/ui/resources/changes-empty";
import { infraNodesQuery } from "@/queries/infra";
import { errorListQuery } from "@/queries/errors";
import { logHistogramQuery, logsSummaryQuery } from "@/queries/observe-logs";
import { sloDomainsQuery } from "@/queries/observe-slo";
import { serviceRowsQuery } from "@/queries/services";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/window";
import { targetSpanText } from "@/ui/slo/budget";
import type { ReactNode } from "react";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { LogHistogram } from "@/ui/logs/LogHistogram";
import { Dot, Meter, UiLink, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { ServicesTable } from "@/ui/services/ServicesTable";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { splitQuiet } from "@/ui/slo/quiet";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/ui/paths";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { notFetched } from "@/lib/view-error";

const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" ? tone : "");

/** 卡片标题 + 它的时间窗（小字） */
function Titled({ title, window }: { title: ReactNode; window: string }) {
  return (
    <>
      {title}
      {window && <small className="mut2 xs" style={{ fontWeight: 400, marginLeft: 8 }}>{window}</small>}
    </>
  );
}
const LAST_HOUR = uiRangeParams({ kind: "preset", preset: "1h" });
/** 总览的服务、对外入口两张卡并排，各列几行 */
const HOME_ROWS = 6;

/** 总览的节点一排三个，最多三排 */
const HOME_NODES = 9;

/** 放得下时照原样全列；放不下时有问题的先列，其余照原来的先后 */
export function homeNodes<T extends { status: { tone: string } }>(nodes: T[]): T[] {
  if (nodes.length <= HOME_NODES) return nodes;
  const calm = (x: T) => x.status.tone === "ok";
  return [...nodes.filter((x) => !calm(x)), ...nodes.filter(calm)].slice(0, HOME_NODES);
}

export function HomeServices({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.services;
  // 总览的卡片不随顶栏：不带时间窗，后端按快照的最近 15 分钟给（window 写明）
  const query = useQuery(serviceRowsQuery(clusterId, {}));
  const rows = query.data?.items ?? [];
  const win = query.data ? windowText(query.data.window, t.ui.home.win) : "";
  // 几个正常、几个不正常、几个还说不准（后端数好，服务页那句与最上面那几句是同一个数）；只列影响最大的前几个，比总数少时写明
  const health = query.data?.facets.health;
  const counts = health && health.ok < rows.length ? ([["ok", health.ok], ["bad", health.bad], ["unknown", health.unknown]] as const).filter(([, n]) => n > 0).map(([k, n]) => fill(h[k], { n })) : [];
  const sum = health && rows.length > 0 && health.ok === rows.length ? fill(h.fine, { n: rows.length }) : counts.join(t.ui.join.comma);
  const aside = [sum, rows.length > HOME_ROWS ? fill(h.shown, { shown: HOME_ROWS }) : "", h.all].filter(Boolean).join(" · ");
  return (
    <Card title={<Titled title={h.title} window={win} />} aside={<UiLink href={paths.services()}>{aside}</UiLink>} className="c8">
      <QueryBlock signal="traces" query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={fill(h.empty, { window: win })}>
        {(d) => <ServicesTable compact rows={d.items.slice(0, HOME_ROWS)} />}
      </QueryBlock>
    </Card>
  );
}

/** 出事时：只列受影响的服务（后端判的），其余收成一句 */
export function AffectedServices({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.now;
  const query = useQuery(serviceRowsQuery(clusterId, {}));
  const bad = query.data?.items.filter((x) => x.status.tone === "warn" || x.status.tone === "crit") ?? []; // 还说不准的不算受影响，也不算正常
  const fine = query.data?.items.filter((x) => x.status.tone === "ok").length ?? 0;
  return (
    <Card title={<Titled title={h.affected} window={query.data ? windowText(query.data.window, t.ui.home.win) : ""} />} aside={<UiLink href={paths.services()}>{query.data ? fill(h.restFine, { n: fine }) : t.ui.home.services.all}</UiLink>} className="c8">
      <QueryBlock signal="traces" query={query} requireCluster isEmpty={() => bad.length === 0} empty={fill(h.noneAffected, { n: fine })}>
        {() => <ServicesTable compact rows={bad} />}
      </QueryBlock>
    </Card>
  );
}

export function HomeIngress({ clusterId, className }: { clusterId: string; className: string }) {
  const { t } = useI18n();
  const h = t.ui.home.ingress;
  const router = useRouter();
  const query = useQuery(sloDomainsQuery(clusterId, "24h"));
  const d0 = query.data;
  // 达标按各入口的目标窗口、色带按后端选的那一档（都随数据给）
  const win = d0 ? fill(h.window, { target: targetSpanText(d0.summary.windowDays, t.ui.slo.targetSpan), bars: t.ui.slo.windows[d0.window] ?? d0.window }) : "";
  return (
    <Card title={<Titled title={h.title} window={win} />} aside={<UiLink href={paths.slo()}>{query.data ? fill(h.aside, { n: query.data.domains.length }) : h.asidePlain}</UiLink>} className={className}>
      <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={h.empty}>
        {(d) => {
          // 只列最要紧的几个（后端排好）；其余与没有请求的收成一行
          const { busy, quiet } = splitQuiet(d.domains);
          const rest = Math.max(0, busy.length - HOME_ROWS);
          const others = [rest > 0 && fill(h.rest, { n: rest }), quiet.length > 0 && fill(h.quiet, { n: quiet.length })].filter(Boolean);
          return (
            <>
              <DomainsTable compact domains={busy.slice(0, HOME_ROWS)} windowDays={d.summary.windowDays} selected="" onSelect={(host) => router.push(paths.slo(host))} />
              {others.length > 0 && (
                <div className="xs mut2" style={{ padding: "8px 16px 12px" }}>
                  <UiLink href={paths.slo()}>{others.join(h.sep)} →</UiLink>
                </div>
              )}
            </>
          );
        }}
      </QueryBlock>
    </Card>
  );
}

export function HomeNodes({ clusterId, className }: { clusterId: string; className: string }) {
  const { t } = useI18n();
  const h = t.ui.home.nodes;
  const n = t.ui.infra.nodes;
  const query = useQuery(infraNodesQuery(clusterId));
  const win = query.data ? t.ui.home.win.now : "";
  const meter = (label: string, pct: number | null, tone: Tone, none = n.noReading) => (
    <div className={`mt${tone ? ` ${tone}` : ""}`}>
      <span>{label}</span>
      {pct === null ? <span>{none}</span> : <Meter value={pct} tone={tone} />}
      <em>{pct === null ? "" : `${Math.round(pct)}%`}</em>
    </div>
  );
  return (
    <Card title={<Titled title={h.title} window={win} />} aside={<UiLink href={paths.infra()}>{!query.data ? h.asidePlain : query.data.length > HOME_NODES ? fill(h.asideTop, { shown: HOME_NODES, n: query.data.length }) : fill(h.aside, { n: query.data.length })}</UiLink>} className={className}>
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(d) => d.length === 0} empty={h.empty}>
        {(all) => {
          const nodes = homeNodes(all);
          return (
          <div className={`node-grid${nodes.length === 4 || nodes.length === 2 ? " two-col" : ""}`}>
            {nodes.map((x) => {
              const missing = new Set(x.unavailable ?? []);
              const notYet = x.pending?.includes("cpu") ?? false; // 刚接上：CPU 要两次采样才算得出
              const tone = toneOf(x.status.tone);
              const disk = x.primaryDiskIndex === null ? null : x.disks[x.primaryDiskIndex];
              return (
                <UiLink key={x.nodeName} className={`node ${tone}`} href={paths.node(x.nodeName)}>
                  <div className="node-h">
                    <Dot tone={tone} />
                    <b>{x.nodeName}</b>
                    <span>{n.roles[x.role] ?? ""}</span>
                  </div>
                  {meter(h.cpu, missing.has("cpu") || notYet ? null : x.cpu.usagePct, "", notYet ? n.notYet : undefined)}
                  {meter(h.mem, missing.has("memory") ? null : x.memory.usagePct, x.status.code === "memory_tight" ? tone : "")}
                  {meter(h.disk, !disk || missing.has("disks") ? null : disk.usagePct, x.status.code === "disk" ? tone : "")}
                  <div className="node-f">
                    {missing.has("temperature") ? "" : `${fill(h.temp, { n: Math.round(x.temperature.cpuTempC) })} · `}
                    {fill(h.pods, { n: x.pods })}
                  </div>
                </UiLink>
              );
            })}
          </div>
          );
        }}
      </QueryBlock>
    </Card>
  );
}

export function HomeLogs({ clusterId, className }: { clusterId: string; className: string }) {
  const { t } = useI18n();
  const h = t.ui.home.logs;
  const summary = useQuery(logsSummaryQuery(clusterId));
  // 摘要只数应用日志，柱图与总数跟它同一个口径；容器日志另写一句（日志页两类都看得到）
  const histogram = useQuery(logHistogramQuery(clusterId, { ...LAST_HOUR, kind: "app" }));
  const errors = useQuery(errorListQuery(clusterId, LAST_HOUR, {}));
  const noTelemetry = useNoTelemetry();
  const s = summary.data;
  const topError = errors.data?.items[0];
  const w = t.ui.home.win;
  // 条数来自快照的摘要、柱图与「出现最多的错误」各按自己的接口：三个窗口各写各的
  const parts = [
    notFetched(summary) ? h.totalFailed : "",
    s ? `${fill(h.total, { window: windowText(s.window, w), n: grouped(s.totalEntries) })} · ${fill(h.errors, { n: grouped(s.severityCounts.ERROR ?? 0) })}` : "",
    histogram.data?.window ? fill(h.chart, { window: windowText(histogram.data.window, w) }) : "",
    histogram.data?.containerLogs ? fill(h.containers, { n: grouped(histogram.data.containerLogs) }) : "",
  ];
  const errorsWindow = errors.data ? windowText(errors.data.window, w) : "";
  return (
    <LogHistogram
      query={histogram}
      className={className}
      title={<UiLink href={paths.logs()}>{h.title}</UiLink>}
      sub={parts.filter(Boolean).join(" · ")}
      after={
        topError ? (
          <UiLink className="logs-top" href={paths.error(topError.fingerprint)}>
            {fill(h.topError, { window: errorsWindow, service: topError.service, n: grouped(topError.count) })}
            <code>{topError.sampleMessage ? `${topError.type || topError.operation}: ${topError.sampleMessage}` : topError.type || topError.operation}</code>
          </UiLink>
        ) : errors.data ? (
          <div className="logs-top">{fill(h.noErrors, { window: errorsWindow })}</div>
        ) : (
          !noTelemetry && notFetched(errors) && <div className="logs-top"><LoadFailed query={errors} line what={h.topErrorFailed} /></div>
        )
      }
    />
  );
}

/** 总览：后端默认时间窗里的前 shown 条变更（window 写明），全部在变更页 */
export function HomeChanges({ clusterId, className, shown }: { clusterId: string; className: string; shown: number }) {
  const { t } = useI18n();
  const h = t.ui.home.changes;
  const now = useNow(60_000);
  const query = useQuery(changesQuery(clusterId, { limit: shown }));
  const total = query.data?.total ?? 0;
  // 不给时间窗：后端取默认的一段（window 写明）
  const win = query.data ? windowText(query.data.window, t.ui.home.win) : "";
  return (
    <Card title={<Titled title={h.title} window={win} />} aside={<UiLink href={paths.changes()}>{total > 0 ? fill(h.asideCount, { window: win, n: total }) : h.aside}</UiLink>} className={className}>
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.rows.length === 0} empty={changesEmptyText(query.data, fill(h.empty, { window: win }), h.emptySince)}>
        {(d) => (
          <div className="chg-list">
            {d.rows.map((c) => (
              <ChangeRow key={c.id} row={c} now={now} showEntity />
            ))}
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
