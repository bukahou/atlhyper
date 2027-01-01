"use client";

/**
 * 出错的请求：信息都一样时只说一次，表里只列不同的地方（时刻、状态码、耗时、Pod）；第一条带同一请求的日志（logs.read）。
 */
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { podTail, samplesLead } from "@/ui/errors/detail";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rowTime, seriesCrossesDays } from "@/lib/format/time";
import { logLevelTone } from "@/ui/logs/log-level";
import { paths, type PathRange } from "@/lib/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { NeedText } from "@/ui/states/Locked";

/** 第一条请求的日志先列几条 */
const LOGS_SHOWN = 3;

export function RequestsCard({ d, keepRange, messageAbove, wide }: { d: ErrorGroupDetail; keepRange: PathRange; messageAbove: boolean; wide: boolean }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.requests;
  const lead = samplesLead(d.sampleCommon, d.samples.length, messageAbove, x);
  const common = d.sampleCommon;
  const withDate = seriesCrossesDays(d.samples.map((s) => Date.parse(s.at)));
  return (
    <Card title={x.title} aside={<UiLink href={paths.traces({ name: d.group.service, namespace: d.group.namespace, env: d.group.environment }, keepRange)}>{x.all}</UiLink>} className={wide ? "c12" : "ed-reqs"}>
      {d.samples.length === 0 ? (
        <Empty>{x.empty}</Empty>
      ) : (
        <>
          {(lead.text || lead.message || common.rootOperation) && (
            <div className="ed-same">
              {lead.text && <p>{lead.text}</p>}
              {lead.message && <p className="ed-quote">{lead.message}</p>}
              {common.rootOperation && <p>{fill(x.root, { service: common.rootService, operation: common.rootOperation })}</p>}
            </div>
          )}
          <ul>
            {d.samples.map((s, i) => (
              <li key={`${s.traceId}/${s.spanId}`}>
                <div className={`ed-req${withDate ? " dated" : ""}`}>
                  <b>{rowTime(s.at, withDate)}</b>
                  <span>{s.statusCode || "—"}</span>
                  <span>{msText(s.durationMs, t.ui.services.units)}</span>
                  <span className="mono clip" title={s.pod}>{podTail(s.pod)}</span>
                  <UiLink className="ed-link" href={paths.trace(s.traceId)}>{x.open}</UiLink>
                </div>
                {(lead.perRow || !common.sameRequest) && (
                  <p className="ed-diff">{[!common.sameRequest && s.rootOperation && fill(x.rootOne, { service: s.rootService, operation: s.rootOperation }), lead.perRow && s.message].filter(Boolean).join(" · ")}</p>
                )}
                {i === 0 && <SampleLogs d={d} keepRange={keepRange} />}
              </li>
            ))}
          </ul>
        </>
      )}
    </Card>
  );
}

function SampleLogs({ d, keepRange }: { d: ErrorGroupDetail; keepRange: PathRange }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.requests;
  if (d.locks.logs) return <p className="ed-diff"><NeedText need="logs.read" text={x.logsLocked} /></p>;
  if (d.logs.length === 0) return <p className="ed-diff">{x.noLogs}</p>;
  const line = (l: ErrorGroupDetail["logs"][number], i: number) => (
    <li key={`${l.at}/${i}`}>
      <Dot tone={logLevelTone(l.level)} />
      <span>{l.service === d.group.service ? fill(x.log, { body: l.body }) : fill(x.logOf, { service: l.service, body: l.body })}</span>
    </li>
  );
  return (
    <div className="ed-logs">
      <ul>{d.logs.slice(0, LOGS_SHOWN).map(line)}</ul>
      {d.logs.length > LOGS_SHOWN && (
        <details className="ed-more">
          <summary>{fill(x.moreLogs, { n: d.logs.length - LOGS_SHOWN })}</summary>
          <ul>{d.logs.slice(LOGS_SHOWN).map(line)}</ul>
        </details>
      )}
      <UiLink className="ed-link" href={paths.logs({ name: d.group.service, namespace: d.group.namespace, env: d.group.environment }, keepRange)}>{x.allLogs}</UiLink>
    </div>
  );
}
