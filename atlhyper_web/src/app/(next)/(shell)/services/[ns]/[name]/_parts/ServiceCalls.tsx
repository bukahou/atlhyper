"use client";

/**
 * 调用关系：谁调用它（每秒调用数）、它调用谁（时间花在哪：下游时长占它处理时间的比例）。
 * 每一行下面一行小字：错误率与 P95 以调用方记的为准，被调方自己记的另一小格，两边对不上时一句说明（码由后端判）；
 * 只有被调方的记录时（旧版 Agent）写明依据。认不出是哪个服务的对端只给个数。
 * 服务点进去是那个服务的详情，数据库点进去是中间件里的那一套（几套里有同名的库时下面各写一个）；认不出是哪一套的只显示名字。入口背后的服务（后端给 entryHosts）写出来自哪些入口，点了到 SLO 页那一行。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { OtherTile } from "@/ui/identity/Tile";
import { MiddlewareLinks } from "@/ui/middleware/MiddlewareLinks";
import type { ServiceCall, ServiceCallsUnresolved } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { rpsText } from "@/lib/format/number";
import { Meter, UiLink } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Card } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";
import { callFacts, unresolvedText } from "./call-facts";

/** 两个方向各先列几个 */
const CALLS_SHOWN = 5;

function CallName({ c }: { c: ServiceCall }) {
  const body = (
    <span className="nm">
      {c.type === "service" ? <ServiceName name={c.name} namespace={c.namespace || undefined} small /> : <span className="svc"><OtherTile mark={c.type === "database" ? "DB" : undefined} small /><b>{c.name}</b></span>}
    </span>
  );
  if (c.middleware?.length === 1) return <UiLink href={paths.middleware(c.middleware[0].id)}>{body}</UiLink>;
  return c.type === "service" && c.namespace ? <UiLink href={paths.service(c.namespace, c.name)}>{body}</UiLink> : body;
}

/** 一行下面的小字：调用方的数、被调方的一小格、说明 */
function CallFactsLine({ c }: { c: ServiceCall }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const f = callFacts(c, s.detail.calls, s.units);
  return (
    <div className="dep-facts xs mut2">
      <span>{f.figures}</span>
      {f.callee && <span className="dep-callee">{f.callee}</span>}
      {f.note && <p className={c.mismatch ? "dep-note warn" : "dep-note"}>{f.note}</p>}
      {c.middleware && c.middleware.length > 1 && <p className="dep-note"><MiddlewareLinks refs={c.middleware} /></p>}
    </div>
  );
}

export function ServiceCalls({ callers, callees, unresolved, truncated, entryHosts = [] }: {
  callers: ServiceCall[];
  callees: ServiceCall[];
  unresolved: ServiceCallsUnresolved;
  truncated: boolean;
  entryHosts?: string[];
}) {
  const { t } = useI18n();
  const s = t.ui.services;
  const k = s.detail.calls;
  const maxRps = Math.max(1, ...callers.map((c) => c.rps));
  const upstream = useFirstRows(callers, CALLS_SHOWN);
  const downstream = useFirstRows(callees, CALLS_SHOWN);
  const unresolvedLine = unresolvedText(unresolved, k);
  return (
    <Card title={k.title} aside={<UiLink href={paths.serviceMap()}>{k.mapLink} →</UiLink>} className="c5">
      <div className="card-bd deps">
        <h3>{k.callers}</h3>
        {callers.length === 0 && entryHosts.length === 0 && <p className="sm mut2">{k.none}</p>}
        {entryHosts.length > 0 && (
          <p className="sm mut2">
            {callers.length === 0 ? k.fromEntryOnly : k.fromEntryToo}
            {entryHosts.map((h, i) => (
              <span key={h}>
                {i > 0 && k.entrySep}
                <UiLink href={paths.slo(h)}>{h}</UiLink>
              </span>
            ))}
          </p>
        )}
        {upstream.shown.map((c) => (
          <div key={`${c.namespace}/${c.name}`}>
            <div className="dep">
              <CallName c={c} />
              <Meter value={(c.rps / maxRps) * 100} />
              <em>{rpsText(c.rps, s.units.perSec)}</em>
            </div>
            <CallFactsLine c={c} />
          </div>
        ))}
        {upstream.more}
        <h3>{k.callees}</h3>
        {callees.length === 0 && !unresolvedLine && <p className="sm mut2">{k.none}</p>}
        {downstream.shown.map((c) => (
          <div key={`${c.namespace}/${c.name}`}>
            <div className="dep">
              <CallName c={c} />
              <Meter value={c.timeSharePct} />
              <em>{Math.round(c.timeSharePct)}%</em>
            </div>
            <CallFactsLine c={c} />
          </div>
        ))}
        {downstream.more}
        {unresolvedLine && <p className="xs mut2">{unresolvedLine}</p>}
        {callees.length > 1 && <p className="xs mut2">{k.calleesNote}</p>}
        {truncated && <p className="xs mut2">{k.truncated}</p>}
      </div>
    </Card>
  );
}
