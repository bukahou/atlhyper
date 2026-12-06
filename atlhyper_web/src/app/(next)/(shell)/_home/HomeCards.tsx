"use client";

/**
 * 总览下半部分：服务、对外入口、节点、日志、事件。都复用各页已有的接口与表格，只取前几行，标题旁链到那一页。
 */
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentPageQuery } from "@/queries/aiops";
import { changesQuery } from "@/queries/changes";
import { infraNodesQuery } from "@/queries/infra";
import { errorListQuery } from "@/queries/errors";
import { logHistogramQuery, logsSummaryQuery } from "@/queries/observe-logs";
import { sloDomainsQuery } from "@/queries/observe-slo";
import { serviceRowsQuery } from "@/queries/services";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { activeDurationText, isActive, SEVERITY_TONE } from "@/ui/incidents/format";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { LogHistogram } from "@/ui/logs/LogHistogram";
import { Dot, Meter, UiLink, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { ServicesTable } from "@/ui/services/ServicesTable";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/ui/paths";

const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" ? tone : "");
const LAST_HOUR = uiRangeParams({ kind: "preset", preset: "1h" });
/** 总览的服务卡片列几行 */
const HOME_SERVICES = 6;

export function HomeServices({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.services;
  // 总览的卡片只看最近 15 分钟（快照），不随顶栏
  const query = useQuery(serviceRowsQuery(clusterId, {}));
  const total = query.data?.items.length ?? 0;
  // 只列影响最大的前几个；比总数少时写明
  const aside = total > HOME_SERVICES ? fill(h.asideTop, { shown: HOME_SERVICES, n: total }) : fill(h.aside, { n: total });
  return (
    <Card title={h.title} aside={<UiLink href={paths.services()}>{aside}</UiLink>} className="c7">
      <QueryBlock signal="traces" query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={h.empty}>
        {(d) => <ServicesTable rows={d.items.slice(0, HOME_SERVICES)} />}
      </QueryBlock>
    </Card>
  );
}

export function HomeIngress({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.ingress;
  const router = useRouter();
  const query = useQuery(sloDomainsQuery(clusterId, "24h"));
  return (
    <Card title={h.title} aside={<UiLink href={paths.slo()}>{fill(h.aside, { n: query.data?.domains.length ?? 0 })}</UiLink>} className="c5">
      <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={h.empty}>
        {(d) => <DomainsTable compact domains={d.domains} windowDays={d.summary.windowDays} selected="" onSelect={(host) => router.push(paths.slo(host))} />}
      </QueryBlock>
    </Card>
  );
}

export function HomeNodes({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.nodes;
  const n = t.ui.infra.nodes;
  const query = useQuery(infraNodesQuery(clusterId));
  const meter = (label: string, pct: number | null, tone: Tone) => (
    <div className={`mt${tone ? ` ${tone}` : ""}`}>
      <span>{label}</span>
      {pct === null ? <span>{n.noReading}</span> : <Meter value={pct} tone={tone} />}
      <em>{pct === null ? "" : `${Math.round(pct)}%`}</em>
    </div>
  );
  return (
    <Card title={h.title} aside={<UiLink href={paths.infra()}>{fill(h.aside, { n: query.data?.length ?? 0 })}</UiLink>} className="c5">
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(d) => d.length === 0} empty={h.empty}>
        {(nodes) => (
          <div className="node-grid">
            {nodes.map((x) => {
              const missing = new Set(x.unavailable ?? []);
              const tone = toneOf(x.status.tone);
              const disk = x.primaryDiskIndex === null ? null : x.disks[x.primaryDiskIndex];
              return (
                <UiLink key={x.nodeName} className={`node ${tone}`} href={paths.node(x.nodeName)}>
                  <div className="node-h">
                    <Dot tone={tone} />
                    <b>{x.nodeName}</b>
                    <span>{n.roles[x.role] ?? ""}</span>
                  </div>
                  {meter(h.cpu, missing.has("cpu") ? null : x.cpu.usagePct, "")}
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
        )}
      </QueryBlock>
    </Card>
  );
}

export function HomeLogs({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.logs;
  const summary = useQuery(logsSummaryQuery(clusterId));
  const histogram = useQuery(logHistogramQuery(clusterId, LAST_HOUR));
  const errors = useQuery(errorListQuery(clusterId, LAST_HOUR, {}));
  const s = summary.data;
  const topError = errors.data?.items[0];
  return (
    <LogHistogram
      query={histogram}
      className="c4"
      title={<UiLink href={paths.logs()}>{h.title}</UiLink>}
      sub={s ? `${fill(h.total, { n: grouped(s.totalEntries) })} · ${fill(h.errors, { n: grouped(s.severityCounts.ERROR ?? 0) })}` : ""}
      after={
        topError ? (
          <UiLink className="logs-top" href={paths.error(topError.fingerprint)}>
            {fill(h.topError, { service: topError.service, n: grouped(topError.count) })}
            <code>{topError.sampleMessage ? `${topError.type || topError.operation}: ${topError.sampleMessage}` : topError.type || topError.operation}</code>
          </UiLink>
        ) : (
          errors.data && <div className="logs-top">{h.noErrors}</div>
        )
      }
    />
  );
}

export function HomeIncidents({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.incidents;
  const now = useNow(60_000);
  const query = useQuery(incidentPageQuery(clusterId, 3));
  return (
    <Card title={h.title} aside={<UiLink href={paths.incidents()}>{h.aside}</UiLink>} className="c3">
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.incidents.length === 0} empty={h.empty}>
        {(d) =>
          d.incidents.map((x) => {
            const live = isActive(x.state);
            const dur = activeDurationText(x, t.ui.incidents.duration, t.ui.incidents.table.episodesSum);
            return (
              <UiLink key={x.id} className={`inc${live ? "" : " done"}`} href={paths.incident(x.id)}>
                <Dot tone={live ? (SEVERITY_TONE[x.severity] ?? "") : ""} />
                <b>{x.subjectName}</b>
                <span>
                  {shortDateTime(x.lastActiveAt, now)} · {fill(live ? h.ongoing : h.recovered, { d: dur })}
                </span>
              </UiLink>
            );
          })
        }
      </QueryBlock>
    </Card>
  );
}

/** 总览：最近 24 小时的几条变更（后端默认的时间窗），全部在变更页 */
const HOME_CHANGES = 5;

export function HomeChanges({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const h = t.ui.home.changes;
  const now = useNow(60_000);
  const query = useQuery(changesQuery(clusterId, { limit: HOME_CHANGES }));
  const total = query.data?.total ?? 0;
  return (
    <Card title={h.title} aside={<UiLink href={paths.changes()}>{total > 0 ? fill(h.asideCount, { n: total }) : h.aside}</UiLink>} className="c12">
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={h.empty}>
        {(d) => (
          <div>
            {d.items.map((c) => (
              <ChangeRow key={c.id} item={c} now={now} showEntity />
            ))}
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
