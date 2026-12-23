"use client";

/**
 * 变更（/changes）：全集群的变更与作业，最新的在前。筛选（命名空间、来源、种类、对象）、来源的判断、翻页都在后端，
 * 可选的种类与来源也由后端随响应给。
 * 时间窗：地址里给了 from / to 时用它（从事件的故障链跳来）；只看一个对象时取保留期 30 天；否则跟顶栏的时间。
 * 打开时把「现在」定下来，往前翻页时时间窗不动（新来的变更不会让后面的页错位），点「刷新」再定一次。
 */
import { useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import type { ChangeKind, ChangeOrigin } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { changesPagesQuery } from "@/queries/changes";
import { namespaceListQuery } from "@/queries/cluster-lists";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeWindow, useUiRange } from "@/ui/hooks/useUiRange";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { Btn, Chip } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { changesEmptyText } from "@/ui/resources/changes-empty";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { notFetched } from "@/lib/view-error";

const PAGE_SIZE = 50;
const ENTITY_WINDOW_MS = 30 * 24 * 3600_000; // 变更的保留期

export default function ChangesPage() {
  const { t } = useI18n();
  const s = t.ui.resources.changesPage;
  useCrumbs([{ label: s.crumb }]);
  const sp = useSearchParams();
  const entity = sp.get("entity") ?? "";
  const from = sp.get("from") ?? "";
  const to = sp.get("to") ?? "";
  const [range] = useUiRange(!entity && !(from && to));
  // 时间窗的来源变了（顶栏改了时间、换了对象）就重新定「现在」：换 key 让下面重新挂载
  const windowKey = `${JSON.stringify(range)}|${entity}|${from}|${to}`;
  return <ChangesBody key={windowKey} entity={entity} fixedFrom={from} fixedTo={to} namespaceParam={sp.get("namespace") ?? ""} rangeWindow={(now) => uiRangeWindow(range, now)} />;
}

function ChangesBody({
  entity,
  fixedFrom,
  fixedTo,
  namespaceParam,
  rangeWindow,
}: {
  entity: string;
  fixedFrom: string;
  fixedTo: string;
  namespaceParam: string;
  rangeWindow: (now: number) => [number, number];
}) {
  const { t } = useI18n();
  const s = t.ui.resources.changesPage;
  const c = t.ui.resources.change;
  const router = useRouter();
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const [pinnedAt, setPinnedAt] = useState(() => Date.now());
  const [namespace, setNamespace] = useState(namespaceParam);
  const [origin, setOrigin] = useState<ChangeOrigin | "">("");
  const [kind, setKind] = useState<ChangeKind | "">("");

  let span: [string, string];
  if (fixedFrom && fixedTo) span = [fixedFrom, fixedTo];
  else if (entity) span = [new Date(pinnedAt - ENTITY_WINDOW_MS).toISOString(), new Date(pinnedAt).toISOString()];
  else span = rangeWindow(pinnedAt).map((ms) => new Date(ms).toISOString()) as [string, string];
  const spanText = fixedFrom && fixedTo ? s.windowFixed : entity ? s.windowEntity : s.windowRange;

  const query = useInfiniteQuery(
    changesPagesQuery(clusterId, {
      from: span[0],
      to: span[1],
      limit: PAGE_SIZE,
      ...(entity ? { entity } : {}),
      ...(namespace ? { namespace } : {}),
      ...(origin ? { origins: [origin] } : {}),
      ...(kind ? { kinds: [kind] } : {}),
    }),
  );
  const namespaces = useQuery(namespaceListQuery(clusterId));
  const first = query.data?.pages[0];
  const filters = first?.filters;

  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={s.title}
        desc={s.desc}
        actions={
          <div className="row wrap">
            {entity && (
              <Chip on onClick={() => router.push(paths.changes({ namespace: namespace || undefined }))} title={s.clearEntity}>
                {fill(s.entity, { entity })} ×
              </Chip>
            )}
            <Btn small onClick={() => setPinnedAt(Date.now())}>
              {s.refresh}
            </Btn>
          </div>
        }
      />
      <FilterBar
        groups={[
          { key: "namespace", label: s.namespace, value: namespace, options: [{ value: "", label: notFetched(namespaces) ? fill(t.ui.states.optionsFailed, { all: s.allNamespaces }) : s.allNamespaces }, ...(namespaces.data?.items ?? []).map((n) => ({ value: n.name, label: n.name }))], onChange: setNamespace, as: "select" },
          { key: "kind", label: s.kind, value: kind, options: [{ value: "", label: s.allKinds }, ...(filters?.kinds ?? []).map((k) => ({ value: k, label: s.kinds[k] ?? k }))], onChange: (v) => setKind(v as ChangeKind | ""), as: "select" },
          { key: "origin", label: s.origin, value: origin, options: [{ value: "", label: s.allOrigins }, ...(filters?.origins ?? []).map((o) => ({ value: o, label: c.origin[o] ?? o }))], onChange: (v) => setOrigin(v as ChangeOrigin | "") },
        ]}
      />
      <Card
        title={first ? fill(s.total, { n: first.total }) : s.title}
        aside={<span>{fill(spanText, { from: shortDateTime(span[0], now), to: shortDateTime(span[1], now) })}</span>}
        className="c12"
      >
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.pages[0].rows.length === 0} empty={changesEmptyText(query.data?.pages[0], s.empty, t.ui.home.changes.emptySince)} onClearFilters={namespace || origin || kind ? () => { setNamespace(""); setOrigin(""); setKind(""); } : undefined}>
          {(d) => (
            <div className="chg-list">
              {d.pages.flatMap((p) => p.rows).map((row) => (
                <ChangeRow key={row.id} row={row} now={now} showEntity />
              ))}
              {query.hasNextPage && (
                <div className="chg-ft">
                  <Btn small onClick={() => query.fetchNextPage()} disabled={query.isFetchingNextPage}>
                    {fill(s.more, { n: PAGE_SIZE })}
                  </Btn>
                </div>
              )}
            </div>
          )}
        </QueryBlock>
      </Card>
    </main>
  );
}
