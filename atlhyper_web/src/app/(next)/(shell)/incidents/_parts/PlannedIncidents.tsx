"use client";

/**
 * 事件列表上方那一行「计划内 N 起」：默认收起，点开在下面列出来（同一个筛选条件；开与收写在地址里，由页面管）。
 * N 为 0 时这一块不出（页面判断）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentPageQuery, type IncidentFilter } from "@/queries/aiops";
import { fill } from "@/ui/format/template";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { IncidentListFooter } from "./IncidentListFooter";
import { IncidentTable } from "./IncidentTable";

const PAGE = 50;

interface Props {
  clusterId: string;
  filter: IncidentFilter;
  count: number;
  open: boolean;
  onToggle: () => void;
}

export function PlannedIncidents({ clusterId, filter, count, open, onToggle }: Props) {
  const { t } = useI18n();
  const s = t.ui.expected.list;
  return (
    <>
      <button type="button" className="inc-planned" aria-expanded={open} onClick={onToggle}>
        <b>{fill(s.count, { n: count })}</b>
        <span>{s.hint}</span>
        <em>{open ? s.hide : s.show}</em>
      </button>
      {open && (
        <div className="inc-planned-list">
          <PlannedList key={filter} clusterId={clusterId} filter={filter} />
        </div>
      )}
    </>
  );
}

function PlannedList({ clusterId, filter }: Pick<Props, "clusterId" | "filter">) {
  const { t } = useI18n();
  const [limit, setLimit] = useState(PAGE);
  const list = useQuery(incidentPageQuery(clusterId, limit, filter, "only"));
  const shown = list.data?.incidents ?? [];
  const total = list.data?.total ?? 0;
  return (
    <>
      <QueryBlock query={list} requireCluster isEmpty={(d) => d.incidents.length === 0} empty={t.ui.incidents.table.empty}>
        {(d) => <IncidentTable incidents={d.incidents} label={t.ui.expected.list.title} />}
      </QueryBlock>
      {shown.length < total && <IncidentListFooter shown={shown.length} total={total} page={PAGE} busy={list.isFetching} onMore={() => setLimit((n) => n + PAGE)} />}
    </>
  );
}
