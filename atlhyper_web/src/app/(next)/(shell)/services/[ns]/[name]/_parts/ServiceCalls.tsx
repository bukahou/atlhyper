"use client";

/**
 * 调用关系：谁调用它（每秒调用数）、它调用谁（时间花在哪：下游时长占它处理时间的比例）。
 * 服务点进去是那个服务的详情；数据库等没有详情页的只显示名字。入口背后的服务（后端给 entryHosts）写出来自哪些入口，点了到 SLO 页那一行。
 */
import type { ServiceCall } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { rpsText } from "@/ui/format/number";
import { Dot, Meter, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";

function CallName({ c }: { c: ServiceCall }) {
  const body = (
    <span className="nm">
      <Dot tone="" />
      <b>{c.name}</b>
    </span>
  );
  return c.type === "service" && c.namespace ? <UiLink href={paths.service(c.namespace, c.name)}>{body}</UiLink> : body;
}

export function ServiceCalls({ callers, callees, entryHosts = [] }: { callers: ServiceCall[]; callees: ServiceCall[]; entryHosts?: string[] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const k = s.detail.calls;
  const maxRps = Math.max(1, ...callers.map((c) => c.rps));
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
        {callers.map((c) => (
          <div key={`${c.namespace}/${c.name}`} className="dep">
            <CallName c={c} />
            <Meter value={(c.rps / maxRps) * 100} />
            <em>{rpsText(c.rps, s.units.perSec)}</em>
          </div>
        ))}
        <h3>{k.callees}</h3>
        {callees.length === 0 && <p className="sm mut2">{k.none}</p>}
        {callees.map((c) => (
          <div key={`${c.namespace}/${c.name}`} className="dep">
            <CallName c={c} />
            <Meter value={c.timeSharePct} />
            <em>{Math.round(c.timeSharePct)}%</em>
          </div>
        ))}
        {callees.length > 1 && <p className="xs mut2">{k.calleesNote}</p>}
      </div>
    </Card>
  );
}
