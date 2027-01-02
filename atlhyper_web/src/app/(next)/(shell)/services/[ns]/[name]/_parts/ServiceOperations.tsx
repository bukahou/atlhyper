"use client";

/**
 * 接口（先后都是后端给的）：概览里两张小表，最慢的几个与失败最多的几个（没有失败的不出现）；「接口」页签是全部，按 P95 从慢到快。
 * 与链路页的接口清单是同一份数，点一行到那一页打开这个接口。
 */
import type { ServiceDetailView, ServiceOperation } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { grouped, msText, percentText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { paths, type ServiceRef } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { Table, type Column } from "@/ui/primitives/table";

/** 概览里最慢的先列几个 */
const SLOWEST = 5;

function useOperationCells(service: ServiceRef) {
  const { t } = useI18n();
  const s = t.ui.services;
  const o = s.detail.operations;
  const ms = (v: number) => msText(v, s.units);
  const num = (key: string, header: string, width: string): Column => ({ key, header, width, align: "right" });
  return {
    columns: {
      name: { key: "name", header: o.name, width: "minmax(140px,1.6fr)" } as Column,
      requests: num("requests", o.requests, "92px"), rps: num("rps", s.cols.rps, "76px"), failed: num("failed", o.failed, "92px"), error: num("error", s.cols.error, "64px"),
      p50: num("p50", s.cols.p50, "80px"), p95: num("p95", s.cols.p95, "80px"), p99: num("p99", s.cols.p99, "80px"),
    },
    row: (r: ServiceOperation) => ({
      key: r.name,
      href: paths.traceOperation(service, r.name),
      cells: {
        name: <span className="mono" title={r.name}>{r.name}</span>,
        requests: r.fewRequests ? <span className="mut2" title={o.fewWhy}>{fill(o.few, { n: grouped(r.requests) })}</span> : <span className="num">{grouped(r.requests)}</span>,
        rps: <span className="num">{rpsText(r.rps, s.units.perSec)}</span>,
        failed: <span className={r.failed > 0 ? "num t-crit" : "num"}>{grouped(r.failed)}</span>,
        error: <span className={r.errorPct > 0 ? "num t-crit" : "num"}>{percentText(r.errorPct, 2)}%</span>,
        p50: <span className="num">{ms(r.p50Ms)}</span>,
        p95: <span className="num">{ms(r.p95Ms)}</span>,
        p99: <span className="num">{ms(r.p99Ms)}</span>,
      },
    }),
  };
}

interface OperationsProps {
  service: ServiceRef;
  operations: ServiceDetailView["operations"];
  /** 接口统计没查到：空着不等于没有接口 */
  unread: boolean;
}

export function TopOperations({ service, operations, unread, failing, href, className }: OperationsProps & { failing: ServiceDetailView["failingOperations"]; /** 「接口」页签 */ href: string; className: string }) {
  const { t } = useI18n();
  const o = t.ui.services.detail.operations;
  const { columns: c, row } = useOperationCells(service);
  return (
    <Card title={o.title} aside={operations.length > SLOWEST ? <UiLink href={href}>{fill(o.all, { count: operations.length })} →</UiLink> : null} className={`top-ops ${className}`}>
      {operations.length === 0 ? <Empty>{unread ? o.unread : o.empty}</Empty> : (
        <>
          <h3>{o.slowest}</h3>
          <Table ownPhone dense label={o.slowest} columns={[c.name, c.requests, c.p50, c.p95]} rows={operations.slice(0, SLOWEST).map(row)} />
          {failing.length > 0 && (
            <>
              <h3>{o.failing}</h3>
              <Table ownPhone dense label={o.failing} columns={[c.name, c.requests, c.failed, c.error]} rows={failing.map(row)} />
            </>
          )}
        </>
      )}
    </Card>
  );
}

export function ServiceOperations({ service, operations, unread }: OperationsProps) {
  const { t } = useI18n();
  const o = t.ui.services.detail.operations;
  const { columns: c, row } = useOperationCells(service);
  return (
    <Card title={o.title} aside={unread ? null : <span>{fill(o.count, { count: operations.length })}</span>} className="c12">
      {operations.length === 0 ? <Empty>{unread ? o.unread : o.empty}</Empty> : (
        <Table dense label={o.title} columns={[c.name, c.requests, c.rps, c.error, c.p50, c.p95, c.p99]} rows={operations.map(row)} />
      )}
    </Card>
  );
}
