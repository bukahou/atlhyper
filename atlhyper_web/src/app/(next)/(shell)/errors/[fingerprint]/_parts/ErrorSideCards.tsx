"use client";

/**
 * 错误详情下方的三张卡片：以前出现过的几回、样例请求（traces.read）、样例请求的日志（logs.read）。
 * 没有权限时原地显示锁（后端已经不给内容，这里只按 locks 显示）。
 */
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { logLevelTone } from "@/ui/logs/log-level";
import { Locked } from "@/ui/states/Locked";
import { paths, type PathRange } from "@/ui/paths";

export function EpisodesCard({ d }: { d: ErrorGroupDetail }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.episodes;
  const now = useNow(60_000);
  return (
    <Card title={x.title} aside={<span>{x.aside}</span>}>
      {d.episodes.length === 0 ? (
        <Empty>{x.empty}</Empty>
      ) : (
        d.episodes.map((e) => {
          const body = (
            <>
              <Dot tone={e.endedAt === "" ? "crit" : ""} />
              <b>{fill(x.started, { at: shortDateTime(e.startedAt, now), n: e.count })}</b>
              <span>
                {e.endedAt === "" ? x.ongoing : fill(x.ended, { at: shortDateTime(e.endedAt, now) })}
                {e.incidentId && ` · ${x.incident}`}
              </span>
            </>
          );
          return e.incidentId ? (
            <UiLink key={e.startedAt} className={`inc${e.endedAt === "" ? "" : " done"}`} href={paths.incident(e.incidentId)}>
              {body}
            </UiLink>
          ) : (
            <div key={e.startedAt} className={`inc${e.endedAt === "" ? "" : " done"}`}>
              {body}
            </div>
          );
        })
      )}
    </Card>
  );
}

export function SamplesCard({ d, keepRange }: { d: ErrorGroupDetail; keepRange: PathRange }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.samples;
  const sources = t.ui.errors.detail.stack.source;
  const now = useNow(60_000);
  return (
    <Card title={x.title} aside={<UiLink href={paths.traces(d.group.service, keepRange)}>{x.aside}</UiLink>}>
      {d.locks.content ? (
        <div className="card-bd">
          <Locked need="traces.read" />
        </div>
      ) : d.samples.length === 0 ? (
        <Empty>{x.empty}</Empty>
      ) : (
        d.samples.map((sm) => (
          <UiLink key={`${sm.traceId}/${sm.spanId}`} className="inc" href={paths.trace(sm.traceId)}>
            <Dot tone="crit" />
            <b className="mono sm">{sm.rootOperation ? fill(x.root, { operation: sm.rootOperation, service: sm.rootService }) : d.group.operation}</b>
            <span>
              {[
                sm.peer && fill(x.peer, { peer: sm.peer }),
                sm.statusCode > 0 && fill(x.status, { code: sm.statusCode }),
                sm.message,
                sm.errorSource && (sources[sm.errorSource] ?? sm.errorSource),
                fill(x.duration, { at: shortDateTime(sm.at, now), ms: msText(sm.durationMs, t.ui.services.units) }),
                sm.pod,
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </UiLink>
        ))
      )}
    </Card>
  );
}

export function LogsCard({ d, keepRange }: { d: ErrorGroupDetail; keepRange: PathRange }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.logs;
  const now = useNow(60_000);
  return (
    <Card title={x.title} aside={<UiLink href={paths.logs(d.group.service, keepRange)}>{x.aside}</UiLink>}>
      {d.locks.logs ? (
        <div className="card-bd">
          <Locked need="logs.read" />
        </div>
      ) : d.logs.length === 0 ? (
        <Empty>{x.empty}</Empty>
      ) : (
        d.logs.map((l, i) => (
          <div key={`${l.at}/${i}`} className="inc">
            <Dot tone={logLevelTone(l.level)} />
            <b className="mono sm">{l.body}</b>
            <span>{`${shortDateTime(l.at, now)} · ${l.service}`}</span>
          </div>
        ))
      )}
    </Card>
  );
}
