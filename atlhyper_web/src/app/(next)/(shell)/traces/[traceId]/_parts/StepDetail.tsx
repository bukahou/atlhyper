"use client";

/**
 * 瀑布图里点开的一步：同一次调用在两边各记了一段的，先说两边各自花了多久、差在哪；下面是这一段的全部字段（后端解析好的，这里只排版）。
 */
import type { Span, TraceStep } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ServiceName } from "@/ui/identity/ServiceName";
import { Kv } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";

export function StepDetail({ step, spans }: { step: TraceStep; spans: Span[] }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const units = t.ui.services.units;
  const own = spans.find((s) => s.spanId === step.id);
  const caller = step.callerId ? spans.find((s) => s.spanId === step.callerId) : undefined;
  if (!own) return null;
  const between = step.calleeMs === null ? 0 : Math.max(0, step.durationMs - step.calleeMs);
  // 出错只记在调用方那一边（对方没收到、或自己觉得没事）时，两边的都要看得到
  const callerFailed = caller?.statusCode === "Error" && own.statusCode !== "Error";
  return (
    <>
      {caller && step.calleeMs !== null && (
        <p className="two-sides">
          <span><ServiceName name={caller.serviceName} namespace={spanNamespace(caller)} environment={caller.resource?.environment} small /> {fill(d.waited, { ms: msText(step.durationMs, units) })}</span>
          <span><ServiceName name={own.serviceName} namespace={spanNamespace(own)} environment={own.resource?.environment} small /> {fill(d.worked, { ms: msText(step.calleeMs, units) })}</span>
          <span className="mut2">{fill(d.between, { ms: msText(between, units) })}</span>
        </p>
      )}
      {callerFailed && <SpanFacts span={caller} />}
      <SpanFacts span={own} />
    </>
  );
}

const spanNamespace = (s: Span) => s.resource?.serviceNamespace || s.resource?.namespaceName || undefined;

const mono = (key: string, text: string) => <span key={key} className="mono">{text}</span>;

function SpanFacts({ span }: { span: Span }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const f = d.fields;
  const units = t.ui.services.units;
  const operation = span.operation || span.spanName;
  const rows: [string, React.ReactNode][] = [[f.operation, mono("o", operation)]];
  if (operation !== span.spanName) rows.push([f.spanName, mono("n", span.spanName)]);
  rows.push([f.kind, d.kinds[span.spanKind] ?? span.spanKind], [f.service, mono("s", span.serviceName)]);
  const machine = span.resource?.machineName;
  if (machine) rows.push([t.ui.services.outside.machine, <UiLink key="mc" className="mono" href={paths.machine(machine)}>{machine}</UiLink>]);
  if (span.resource?.podName) rows.push(["Pod", mono("pod", span.resource.podName)]);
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
    <div className="span-facts">
      <Kv rows={rows} />
      {span.db?.statement && <div className="codeblk wrapblk">{span.db.statement}</div>}
      {span.error?.stacktrace && <div className="codeblk wrapblk" title={f.stacktrace}>{span.error.stacktrace}</div>}
    </div>
  );
}
