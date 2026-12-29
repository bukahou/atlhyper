"use client";

/**
 * 一台外面的机器的日志（/logs?machine=名字）：系统日志、Docker 容器的、点名的文件，与集群里应用的分开存，没有服务与链路。
 * 要 pod.logs.read，每看一次都记审计，所以不自动刷新：右上角「刷新」。柱图、分布、列表来自同一次查询，往前翻时照第一页的那段时间。
 */
import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import type { MachineLogEntry, MachineLogPage } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { machineLogPagesQuery, machineQuery, machinesQuery } from "@/queries/machines";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { crossesDays, rowTime } from "@/ui/format/time";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { LogBars, LogLegend } from "@/ui/logs/LogBars";
import { LogsOf } from "@/ui/logs/LogsOf";
import { MachineLogRows } from "@/ui/logs/MachineLogRows";
import { paths } from "@/ui/paths";
import { Btn, Chip } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, Empty, Note, PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { MachineLogFacets, type Origin } from "./MachineLogFacets";

export function MachineLogs({ name }: { name: string }) {
  const { t } = useI18n();
  const s = t.ui.machines.logs;
  useCrumbs([{ label: t.ui.logs.crumb, href: paths.logs() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const list = useQuery(machinesQuery(clusterId));
  const found = list.data?.machines.find((m) => m.name === name);
  const canRead = useCan()("pod.logs.read");
  const ready = useSessionReady();
  return (
    <main className="content">
      <PageHeader className="c12" title={t.ui.logs.title} desc={fill(s.desc, { name })} actions={<LogsOf machine={name} />} />
      {!found ? (
        <Card className="c12"><QueryBlock query={list} requireCluster>{() => <Empty>{fill(t.ui.machines.page.notFound, { name })}</Empty>}</QueryBlock></Card>
      ) : ready && !canRead ? (
        <Card className="c12"><div className="card-bd"><Locked need="pod.logs.read" /></div></Card>
      ) : (
        <Logs id={found.id} canRead={ready && canRead} />
      )}
    </main>
  );
}

function Logs({ id, canRead }: { id: string; canRead: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines.logs;
  const { range } = usePageRange();
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const [level, setLevel] = useState<MachineLogEntry["level"] | "">("");
  const [origin, setOrigin] = useState<Origin | null>(null);
  const filter = { ...uiRangeParams(range), ...(search ? { query: search } : {}), ...(level ? { level } : {}), ...(origin ? { source: origin.source, ...(origin.origin ? { origin: origin.origin } : {}) } : {}) };
  const query = useInfiniteQuery(machineLogPagesQuery(id, filter, canRead));
  const drop = useQuery(machineQuery(id)).data?.logDrop;
  const first = query.data?.pages[0];
  const clear = () => { setSearch(""); setDraft(""); setLevel(""); setOrigin(null); };
  const filtered = search !== "" || level !== "" || origin !== null;
  return (
    <>
      <section className="card pad c12 qbar">
        <label className="ask-box">
          <Icon name="search" />
          <input type="text" value={draft} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => e.key === "Enter" && setSearch(draft.trim())} placeholder={t.ui.logs.search} aria-label={t.ui.logs.search} autoComplete="off" />
          <Btn small onClick={() => void query.refetch()} disabled={query.isFetching}>{s.refresh}</Btn>
        </label>
        {filtered && (
          <div className="chips">
            {search && <Chip on onClick={() => { setSearch(""); setDraft(""); }}>{fill(t.ui.logs.filters.searchChip, { q: search })} ✕</Chip>}
            {level && <Chip on onClick={() => setLevel("")}>{fill(t.ui.logs.filters.chip, { label: t.ui.logs.filters.level, value: t.ui.logs.levels[level] })} ✕</Chip>}
            {origin && <Chip on onClick={() => setOrigin(null)}>{fill(t.ui.logs.filters.chip, { label: s.sources[origin.source], value: origin.origin || s.all })} ✕</Chip>}
          </div>
        )}
      </section>
      {drop && (
        <Card className="c12">
          <div className="card-bd"><Note tone="warn">{fill(s.dropped, { n: grouped(drop.lines), size: formatBytes(drop.bytes, 1), limit: formatBytes(drop.bytesPerMinute, 0) })}</Note></div>
        </Card>
      )}
      <Card className="c12" title={t.ui.logs.chart.title} aside={<LogLegend />}>
        <QueryBlock signal="logs" query={query} range={range}>
          {(d) => <LogBars points={d.pages[0].points} />}
        </QueryBlock>
      </Card>
      <MachineLogFacets page={first} level={level} origin={origin} onLevel={setLevel} onOrigin={setOrigin} />
      <Card className="c9" title={t.ui.logs.list.title} aside={first && <span>{fill(s.shown, { to: rowTime(first.window.to, false), n: grouped(first.total) })}</span>}>
        <QueryBlock signal="logs" query={query} range={range} isEmpty={(d) => d.pages[0].logs.length === 0} empty={t.ui.logs.list.empty} onClearFilters={filtered ? clear : undefined}>
          {(d) => <Rows pages={d.pages} />}
        </QueryBlock>
        {query.hasNextPage && <div className="card-bd"><Btn small onClick={() => void query.fetchNextPage()} disabled={query.isFetchingNextPage}>{t.ui.logs.list.more}</Btn></div>}
      </Card>
    </>
  );
}

function Rows({ pages }: { pages: MachineLogPage[] }) {
  const { t } = useI18n();
  const rows = pages.flatMap((p) => p.logs);
  const last = pages[pages.length - 1];
  const { from, to } = pages[0].window;
  return (
    <>
      <MachineLogRows rows={rows} withDate={crossesDays(Date.parse(from), Date.parse(to))} />
      {last.nextOffset === null && rows.length < pages[0].total && <div className="card-bd mut2 sm">{fill(t.ui.logs.list.capped, { max: grouped(last.maxRows) })}</div>}
    </>
  );
}
