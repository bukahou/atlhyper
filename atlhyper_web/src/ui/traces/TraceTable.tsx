"use client";

/**
 * 请求清单（链路页与服务详情的慢请求共用；顺序是后端给的：按耗时倒序）。耗时条的长短相对这一页最慢的一条（只是显示比例）。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { TraceSummary } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { rowTime, seriesCrossesDays } from "@/ui/format/time";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

/** 服务端的错标红；全是调用方的问题的不标（错误页同一个规矩） */
const toneOf = (x: TraceSummary) => (x.errorClass === "client" ? "" : x.hasError ? "crit" : x.slowerThanUsual ? "warn" : "");

/** withDate：每行时间带不带日期（页面按顶栏的时间窗跨不跨天给；不给时看这几行自己跨不跨天）；showService：几个服务的混在一起时写出是谁收到的 */
export function TraceTable({ traces, withDate, showService }: { traces: TraceSummary[]; withDate?: boolean; showService?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.traces.list;
  const units = t.ui.services.units;
  const max = Math.max(1, ...traces.map((x) => x.durationMs));
  const dated = withDate ?? seriesCrossesDays(traces.map((x) => Date.parse(x.timestamp)));
  return (
    <Table
      label={s.title}
      dense
      columns={[
        { key: "time", header: s.time, width: dated ? "128px" : "90px" },
        { key: "operation", header: s.operation, width: "minmax(110px,1.3fr)" },
        { key: "through", header: s.through, width: "minmax(104px,1fr)" },
        { key: "duration", header: s.duration, width: "minmax(120px,1.5fr)" },
        { key: "result", header: "", width: traces.some((x) => x.errorClass) ? "112px" : traces.some((x) => x.slowerThanUsual) ? "90px" : "60px", align: "right" },
      ]}
      rows={traces.map((x) => ({
        key: x.traceId,
        href: paths.trace(x.traceId),
        cells: {
          time: <span className="num">{rowTime(x.timestamp, dated)}</span>,
          operation: <span className="op">{showService && <ServiceName name={x.rootService} small />}<span className="mono">{x.rootOperation}</span></span>,
          through: <span className="mut2">{fill(s.throughText, { services: x.serviceCount, spans: x.spanCount })}</span>,
          duration: (
            <MeterValue value={(x.durationMs / max) * 100} tone={toneOf(x)}>
              {msText(x.durationMs, units)}
            </MeterValue>
          ),
          result: <Tag tone={toneOf(x)}>{x.errorClass === "client" ? t.ui.errors.classes.client : x.hasError ? s.error : x.slowerThanUsual ? s.slower : s.ok}</Tag>,
        },
      }))}
    />
  );
}
