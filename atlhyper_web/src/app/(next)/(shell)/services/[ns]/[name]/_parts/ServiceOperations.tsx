"use client";

/**
 * 接口表（顺序是后端给的：按 P95 从慢到快）。概览里只放最慢的几个，「接口」页签放全部。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Card, Empty } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";

export function ServiceOperations({ operations, limit, className = "c12" }: { operations: ServiceDetailView["operations"]; limit?: number; className?: string }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const o = s.detail.operations;
  const rows = limit ? operations.slice(0, limit) : operations;
  const ms = (v: number) => msText(v, s.units);
  return (
    <Card title={o.title} aside={<span>{limit && operations.length > limit ? fill(o.top, { count: limit }) : fill(o.count, { count: operations.length })}</span>} className={className}>
      {rows.length === 0 ? (
        <Empty>{o.empty}</Empty>
      ) : (
        <Table
          label={o.title}
          dense
          columns={[
            { key: "name", header: o.title, width: "minmax(140px,1.6fr)" },
            { key: "rps", header: s.cols.rps, width: "64px", align: "right" },
            { key: "error", header: s.cols.error, width: "70px", align: "right" },
            { key: "p50", header: s.cols.p50, width: "80px", align: "right" },
            { key: "p95", header: s.cols.p95, width: "80px", align: "right" },
            { key: "p99", header: s.cols.p99, width: "80px", align: "right" },
          ]}
          rows={rows.map((r) => ({
            key: r.name,
            cells: {
              name: <span className="mono">{r.name}</span>,
              rps: <span className="num">{rpsText(r.rps, s.units.perSec)}</span>,
              error: <span className="num">{r.errorPct}%</span>,
              p50: <span className="num">{ms(r.p50Ms)}</span>,
              p95: <span className="num">{ms(r.p95Ms)}</span>,
              p99: <span className="num">{ms(r.p99Ms)}</span>,
            },
          }))}
        />
      )}
    </Card>
  );
}
