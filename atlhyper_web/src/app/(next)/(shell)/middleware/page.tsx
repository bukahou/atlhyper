"use client";

/**
 * 中间件（/middleware）：一句结论、集群里认得出的数据库与缓存、只从链路里看得到的几处。
 * 一套都没有、关着、Station 没有报过各说各的，都在那句结论里，不留空卡。都是 0 级数据（metrics.read）；应用写的地址另要 traces.read。
 */
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { middlewareQuery } from "@/queries/middleware";
import { ago } from "@/lib/format/time";
import { fill } from "@/lib/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { InsightLine } from "@/ui/insight/InsightLine";
import { SystemsTable } from "@/ui/middleware/SystemsTable";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { NeedText } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { StaleMark } from "@/ui/states/Stale";

export default function MiddlewarePage() {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const title = t.ui.shell.nav.middleware;
  useCrumbs([{ label: title }]);
  const { clusterId } = useCurrentCluster();
  const now = useNow();
  const query = useQuery(middlewareQuery(clusterId));
  const insight = useQuery({ ...middlewareQuery(clusterId), select: (d) => d.insight });
  const d = query.data;
  const own = d?.systems.filter((x) => x.tracesOnly === null) ?? [];
  const traced = d?.systems.filter((x) => x.tracesOnly !== null) ?? [];
  const unheard = own.length > 0 && !own.some((x) => x.usersKnown);
  return (
    <main className="content">
      <div className="c12 log-head svc-head">
        <h1>{title}</h1>
        {d?.checkedAt && <small>{fill(s.page.checked, { ago: ago(d.checkedAt, now, t.ui.time.ago) })}</small>}
        <Hint>{s.how}</Hint>
      </div>
      <InsightLine query={insight} />
      {(!d || own.length > 0) && (
        <Card title={d && s.recognized} className="c12">
          <QueryBlock query={query} requireCluster>
            {() => <StaleMark signal="metrics"><SystemsTable systems={own} label={s.recognized} /></StaleMark>}
          </QueryBlock>
          {unheard && <p className="card-bd sm mut2">{s.users.unknown}</p>}
          {d && d.unmatchedKeys.length > 0 && <p className="card-bd sm">{fill(s.access.unmatched, { keys: d.unmatchedKeys.join(t.ui.join.list) })}</p>}
          {d && d.unrecognizedKeys > 0 && <p className="card-bd sm">{fill(s.access.unrecognized, { n: d.unrecognizedKeys })}</p>}
        </Card>
      )}
      {traced.length > 0 && (
        <Card title={s.traces.title} aside={<span>{s.traces.desc}</span>} className="c12">
          <StaleMark signal="traces"><SystemsTable systems={traced} label={s.traces.title} /></StaleMark>
          {d?.addressHidden && <p className="card-bd sm mut2"><NeedText need="traces.read" text={s.traces.addressHidden} /></p>}
        </Card>
      )}
    </main>
  );
}
