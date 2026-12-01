"use client";

/**
 * 选中的那一段：操作、类型、服务、从开始过了多久、耗时、结果，数据库段带库与语句，出错带错误信息。
 */
import type { Span } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Card, Kv } from "@/ui/primitives/layout";

export function SpanCard({ span }: { span?: Span }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const f = d.fields;
  const units = t.ui.services.units;
  if (!span) return null;
  const rows: [string, React.ReactNode][] = [
    [f.operation, <span key="o" className="mono">{span.spanName}</span>],
    [f.kind, d.kinds[span.spanKind] ?? span.spanKind],
    [f.service, <span key="s" className="mono">{span.serviceName}</span>],
  ];
  if (span.offsetMs !== undefined) rows.push([f.start, fill(f.startText, { ms: msText(span.offsetMs, units) })]);
  rows.push([f.duration, <b key="d">{msText(span.durationMs, units)}</b>]);
  rows.push([f.status, span.statusCode === "Error" ? d.failed : d.ok]);
  if (span.http) rows.push([f.http, <span key="h" className="mono">{[span.http.method, span.http.route ?? span.http.url, span.http.statusCode].filter(Boolean).join(" ")}</span>]);
  if (span.db) rows.push([f.db, <span key="db" className="mono">{[span.db.system, span.db.name].filter(Boolean).join(" · ")}</span>]);
  if (span.error) rows.push([f.error, <span key="e" className="mono">{[span.error.type, span.error.message].filter(Boolean).join(": ")}</span>]);
  return (
    <Card title={d.selected} aside={<span>{span.serviceName}</span>} pad>
      <Kv rows={rows} />
      {span.db?.statement && <div className="codeblk wrapblk" style={{ marginTop: 12 }}>{span.db.statement}</div>}
    </Card>
  );
}
