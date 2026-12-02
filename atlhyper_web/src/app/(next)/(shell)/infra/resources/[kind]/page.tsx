"use client";

/**
 * K8s 资源清单（/infra/resources/{kind}）：页签、左侧分类与个数（后端给）、按名字筛与只看不正常的、这一类的清单。
 * 18 类都有清单；地址里的类型不在其中时显示「还在做」。
 */
import { useState } from "react";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { ResourceGroup } from "@/api/resources";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { resourceCountsQuery } from "@/queries/infra";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { Chip, UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, Empty, PageHeader } from "@/ui/primitives/layout";
import type { KindFilter } from "@/ui/resources/KindTable";
import { CronJobList, DaemonSetList, DeploymentList, JobList, StatefulSetList } from "@/ui/resources/lists/workloads";
import { PodList, ServiceList } from "@/ui/resources/lists/pods-services";
import { IngressList, NamespaceList, NetworkPolicyList, PVCList, PVList, ServiceAccountList } from "@/ui/resources/lists/network-storage";
import { ConfigMapList, EventList, LimitRangeList, ResourceQuotaList, SecretList } from "@/ui/resources/lists/config-policy";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";

const LISTS: Record<string, (p: { clusterId: string; filter: KindFilter }) => React.ReactNode> = {
  deployment: DeploymentList,
  statefulset: StatefulSetList,
  daemonset: DaemonSetList,
  job: JobList,
  cronjob: CronJobList,
  pod: PodList,
  service: ServiceList,
  ingress: IngressList,
  networkpolicy: NetworkPolicyList,
  persistentvolume: PVList,
  persistentvolumeclaim: PVCList,
  serviceaccount: ServiceAccountList,
  namespace: NamespaceList,
  configmap: ConfigMapList,
  secret: SecretList,
  resourcequota: ResourceQuotaList,
  limitrange: LimitRangeList,
  event: EventList,
};

export default function ResourcesPage() {
  const { t } = useI18n();
  const s = t.ui.resources;
  const kind = decodeURIComponent(useParams<{ kind: string }>().kind ?? "");
  const name = s.kinds[kind] ?? kind;
  useCrumbs([{ label: t.ui.infra.crumb, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const counts = useQuery(resourceCountsQuery(clusterId));
  const [text, setText] = useState("");
  const [abnormal, setAbnormal] = useState(false);

  const current = counts.data?.sections.flatMap((sec) => sec.kinds).find((k) => k.kind === kind);
  const group = current?.group as ResourceGroup | undefined;
  // 这一类没有正常与否之分（后端给 null）时不能按「不正常的」筛
  const judged = current?.abnormal != null;
  const List = LISTS[kind];
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.hints[kind] ?? ""} />
      <InfraTabs on={group ?? "workloads"} />
      <section className="card c3 kinds" aria-label={s.title}>
        {(counts.data?.sections ?? []).map((sec) => (
          <div key={sec.key} style={{ display: "contents" }}>
            <h3>{s.sections[sec.key] ?? sec.key}</h3>
            {sec.kinds.map((k) => (
              <UiLink key={k.kind} href={paths.resources(k.kind)} className={k.kind === kind ? "on" : undefined}>
                <span>{s.kinds[k.kind] ?? k.kind}</span>
                <b>{k.count}</b>
              </UiLink>
            ))}
          </div>
        ))}
      </section>
      <div className="col c9">
        <div className="row wrap">
          <label className="ask-box filterbox">
            <Icon name="search" />
            <input type="text" value={text} onChange={(e) => setText(e.target.value)} placeholder={s.filter} autoComplete="off" aria-label={s.filter} />
          </label>
          <Chip on={!abnormal} onClick={() => setAbnormal(false)}>{s.all}</Chip>
          <Chip on={abnormal && judged} onClick={() => setAbnormal(true)} disabled={current !== undefined && !judged} title={current !== undefined && !judged ? s.abnormalNone : undefined}>
            {kind === "event" ? s.warningsOnly : s.abnormal}
            {judged && <b>{current?.abnormal}</b>}
          </Chip>
        </div>
        {List ? (
          <List clusterId={clusterId} filter={{ text, abnormal: abnormal && judged }} />
        ) : (
          <Card title={name} className="c12">
            <Empty>{s.notYet}</Empty>
          </Card>
        )}
      </div>
    </main>
  );
}
