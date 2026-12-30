"use client";

/**
 * 选中的那一段：操作、类型、服务、调的是谁、从开始过了多久、耗时、结果（带状态码），HTTP 的地址，
 * 数据库段带库与语句，远程调用带服务与方法，出错带错误信息或状态信息、异常来自哪里（后端给码）与调用栈。字段都是后端解析好的，这里只排版。
 */
import type { Span } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Card, Kv } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";

const mono = (key: string, text: string) => <span key={key} className="mono">{text}</span>;

export function SpanCard({ span }: { span?: Span }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const f = d.fields;
  const units = t.ui.services.units;
  if (!span) return null;
  const operation = span.operation || span.spanName;
  const rows: [string, React.ReactNode][] = [[f.operation, mono("o", operation)]];
  if (operation !== span.spanName) rows.push([f.spanName, mono("n", span.spanName)]);
  rows.push([f.kind, d.kinds[span.spanKind] ?? span.spanKind], [f.service, mono("s", span.serviceName)]);
  const machine = span.resource?.machineName;
  if (machine) rows.push([t.ui.services.outside.machine, <UiLink key="mc" className="mono" href={paths.machine(machine)}>{machine}</UiLink>]);
  if (span.peer) rows.push([f.peer, mono("p", [span.peer.service, span.peer.address].filter(Boolean).join(" · "))]);
  if (span.offsetMs !== undefined) rows.push([f.start, fill(f.startText, { ms: msText(span.offsetMs, units) })]);
  rows.push([f.duration, <b key="d">{msText(span.durationMs, units)}</b>]);
  const result = span.statusCode === "Error" ? d.failed : d.ok;
  const code = span.http?.statusCode;
  rows.push([f.status, code ? `${result} · ${fill(f.statusCode, { code })}` : result]);
  if (span.http) rows.push([f.http, mono("h", [span.http.method, span.http.url || span.http.path || span.http.route].filter(Boolean).join(" "))]);
  if (span.rpc) rows.push([f.rpc, mono("r", [span.rpc.system, [span.rpc.service, span.rpc.method].filter(Boolean).join("/")].filter(Boolean).join(" · "))]);
  if (span.db) rows.push([f.db, mono("db", [span.db.system, span.db.name, span.db.operation, span.db.table].filter(Boolean).join(" · "))]);
  const errorText = span.error ? [span.error.type, span.error.message].filter(Boolean).join(": ") : "";
  if (errorText) rows.push([f.error, mono("e", errorText)]);
  const source = span.error?.source;
  if (source) {
    const label = d.errorSources[source] ?? source;
    rows.push([f.errorSource, span.error?.sourceService ? fill(d.errorSourceService, { source: label, service: span.error.sourceService }) : label]);
  }
  if (span.statusMessage && span.statusMessage !== span.error?.message) rows.push([f.statusMessage, mono("m", span.statusMessage)]);
  return (
    <Card title={d.selected} aside={<span>{span.serviceName}</span>} pad>
      <Kv rows={rows} />
      {span.db?.statement && <div className="codeblk wrapblk" style={{ marginTop: 12 }}>{span.db.statement}</div>}
      {span.error?.stacktrace && <div className="codeblk wrapblk" style={{ marginTop: 12 }} title={f.stacktrace}>{span.error.stacktrace}</div>}
    </Card>
  );
}
