"use client";

/** 接口清单：每个接口一行。先后、占比、慢不慢都由后端给；点一行在下面展开它的分布与请求 */
import { useState } from "react";
import type { TraceOperation, TraceOperations } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { operationKey } from "@/lib/traces/operations";
import type { TimeRangeParams } from "@/lib/time-range";
import type { OperationSort } from "@/types/observe-query";
import { grouped, msText, percentText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import type { UiRange } from "@/ui/hooks/useUiRange";
import { ServiceName } from "@/ui/identity/ServiceName";
import { MeterValue } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { SortHeader } from "@/ui/primitives/SortHeader";
import { Table } from "@/ui/primitives/table";
import { SamplingTag } from "@/ui/services/SamplingTag";
import { NoMatch } from "@/ui/states/NoMatch";
import { OperationPanel } from "./OperationPanel";

/** 先列几行 */
const FIRST = 50;

interface OperationsTableProps {
  clusterId: string;
  data: TraceOperations;
  rows: TraceOperation[];
  params: TimeRangeParams;
  range: UiRange;
  /** 几个环境的混在一起：每行写上环境 */
  withEnv: boolean;
  sort: OperationSort;
  onSort: (by: OperationSort) => void;
  onClear: () => void;
  /** 一进来就开着的接口（名字）；点过之后听点的 */
  first: string;
}

export function OperationsTable({ clusterId, data, rows, params, range, withEnv, sort, onSort, onClear, first }: OperationsTableProps) {
  const { t } = useI18n();
  const s = t.ui.traces.operations;
  const units = t.ui.services.units;
  const [picked, setPicked] = useState<string | null>(null);
  const named = first ? rows.find((o) => o.name === first) : undefined;
  const open = picked ?? (named ? operationKey(named) : "");
  const { shown, more } = useFirstRows(rows, FIRST);
  if (rows.length === 0) return <NoMatch onClear={onClear} />;
  const head = (by: OperationSort, column: string) => <SortHeader label={column} sortKey={by} current={sort} onSort={onSort} hint={fill(s.sort, { column })} />;
  return (
    <>
      <Table
        ownPhone
        label={s.title}
        columns={[
          { key: "service", header: s.service, width: withEnv ? "minmax(180px,1fr)" : "minmax(120px,.8fr)" },
          { key: "name", header: s.name, width: "minmax(150px,2fr)" },
          { key: "requests", header: head("requests", s.requests), width: "84px", align: "right" },
          { key: "p50", header: head("p50", s.p50), width: "88px", align: "right" },
          { key: "p95", header: head("p95", s.p95), width: "112px", align: "right" },
          { key: "errors", header: head("errors", s.errors), width: "72px", align: "right" },
          { key: "share", header: head("", s.share), width: "minmax(130px,1.1fr)" },
          { key: "open", header: "", width: "14px" },
        ]}
        rows={shown.map((o) => {
          const key = operationKey(o);
          const isOpen = open === key;
          return {
            key,
            open: isOpen,
            onClick: () => setPicked(isOpen ? "" : key),
            after: <OperationPanel key={key} clusterId={clusterId} operation={o} params={params} range={range} />,
            cells: {
              service: <ServiceName name={o.service} namespace={o.namespace} environment={o.environment} small withEnv={withEnv} />,
              name: <span className="op"><span className="mono" title={o.name}>{o.name}</span><SamplingTag sampling={o.sampling} /></span>,
              requests: <span className="num">{grouped(o.requests)}</span>,
              p50: <span className="num">{msText(o.p50Ms, units)}</span>,
              p95: <span className={o.slow ? "num t-warn" : "num"} title={o.usualMs !== null ? fill(s.slowHint, { usual: msText(o.usualMs, units) }) : undefined}>{msText(o.p95Ms, units)}</span>,
              errors: <span className={o.errorPct > 0 ? "num t-crit" : "num"}>{percentText(o.errorPct, 2)}%</span>,
              share: <span title={fill(s.shareHint, { ms: msText(o.totalMs, units), pct: percentText(o.sharePct) })}><MeterValue value={o.barPct}>{percentText(o.sharePct)}%</MeterValue></span>,
              open: <span className="mut2" aria-hidden="true">{isOpen ? "▾" : "▸"}</span>,
            },
          };
        })}
      />
      {more}
      {data.total > data.operations.length && <p className="op-cut mut2 sm">{fill(s.cut, { total: grouped(data.total), n: grouped(data.operations.length) })}</p>}
    </>
  );
}
