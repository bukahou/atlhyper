"use client";

/**
 * 一套数据库、缓存：名字与怎样、哪里不对（没有时一句话）、读数的仪表、TiDB 的存储、曲线、谁在用、各实例；没有内容的几样在最下面收成一行一样。
 * 地址里的三段就是清单里的编号（种类/命名空间/名字，或 traces/种类/摘要），先从清单里认出是哪一套。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { middlewareHistoryQuery, middlewareQuery } from "@/queries/middleware";
import { fill } from "@/ui/format/template";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { rangeHours } from "@/ui/infra/chart-span";
import { systemName } from "@/ui/middleware/texts";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { AccessCard } from "./AccessCard";
import { InstancesCard } from "./InstancesCard";
import { StorageCard } from "./StorageCard";
import { SystemCharts } from "./SystemCharts";
import { SystemFindings } from "./SystemFindings";
import { SystemGauges } from "./SystemGauges";
import { SystemHeader } from "./SystemHeader";
import { SystemIncidents } from "./SystemIncidents";
import { UsersCard } from "./UsersCard";

export function SystemPage() {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const params = useParams<{ kind: string; ns: string; name: string }>();
  const [kind, ns, name] = [params.kind, params.ns, params.name].map((x) => decodeURIComponent(x ?? ""));
  const { clusterId } = useCurrentCluster();
  const list = useQuery(middlewareQuery(clusterId));
  const system = list.data?.systems.find((x) => x.id === `${kind}/${ns}/${name}`);
  const measured = !!system && system.gauges.length > 0;
  const history = useQuery(middlewareHistoryQuery(clusterId, system?.id ?? "", rangeHours(useUiRange()[0]), measured));
  useCrumbs([{ label: t.ui.shell.nav.middleware, href: paths.middleware() }, { label: system ? systemName(system, s) : name }]);

  if (!system) {
    return (
      <main className="content">
        <Card className="c12">
          <QueryBlock query={list} requireCluster>
            {() => <Empty>{fill(s.page.notFound, { name: kind === "traces" ? ns : `${ns}/${name}` })}</Empty>}
          </QueryBlock>
          <div className="card-bd">
            <Btn small href={paths.middleware()}>{s.page.back}</Btn>
          </div>
        </Card>
      </main>
    );
  }
  return (
    <main className="content">
      <SystemHeader system={system} />
      <SystemFindings system={system} addressHidden={list.data?.addressHidden ?? false} />
      <AccessCard system={system} />
      <SystemGauges system={system} />
      <StorageCard system={system} />
      {measured && <SystemCharts history={history} />}
      <UsersCard system={system} addressHidden={list.data?.addressHidden ?? false} />
      <InstancesCard system={system} />
      {!system.tracesOnly && <SystemIncidents incidents={system.incidents} />}
    </main>
  );
}
