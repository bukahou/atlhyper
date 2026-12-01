"use client";

/**
 * 请求清单（链路页与服务详情的慢请求共用；顺序是后端给的：按耗时倒序）。耗时条的长短相对这一页最慢的一条（只是显示比例）。
 */
import type { TraceSummary } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

export function TraceTable({ traces }: { traces: TraceSummary[] }) {
  const { t } = useI18n();
  const s = t.ui.traces.list;
  const units = t.ui.services.units;
  const max = Math.max(1, ...traces.map((x) => x.durationMs));
  return (
    <Table
      label={s.title}
      columns={[
        { key: "time", header: s.time, width: "90px" },
        { key: "operation", header: s.operation, width: "minmax(160px,1.3fr)" },
        { key: "through", header: s.through, width: "minmax(130px,1fr)" },
        { key: "duration", header: s.duration, width: "minmax(150px,1.5fr)" },
        { key: "result", header: "", width: "60px", align: "right" },
      ]}
      rows={traces.map((x) => ({
        key: x.traceId,
        href: paths.trace(x.traceId),
        cells: {
          time: <span className="num">{new Date(x.timestamp).toLocaleTimeString([], { hour12: false })}</span>,
          operation: <span className="mono">{x.rootOperation}</span>,
          through: <span className="mut2">{fill(s.throughText, { services: x.serviceCount, spans: x.spanCount })}</span>,
          duration: (
            <MeterValue value={(x.durationMs / max) * 100} tone={x.hasError ? "crit" : ""}>
              {msText(x.durationMs, units)}
            </MeterValue>
          ),
          result: <Tag tone={x.hasError ? "crit" : ""}>{x.hasError ? s.error : s.ok}</Tag>,
        },
      }))}
    />
  );
}
