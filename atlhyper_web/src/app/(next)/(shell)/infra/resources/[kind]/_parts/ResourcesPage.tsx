"use client";

/**
 * K8s 资源清单（/infra/resources/{kind}）：页签、左侧分类与个数（后端给）、按名字筛与只看不正常的、这一类的清单（不正常的在前，后端排）。
 * 21 类都有清单；地址里的类型不在其中（写错了）时与别的不存在的地址一样，写「没有这个页面」。
 */
import { useState } from "react";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { ResourceGroup } from "@/api/resources";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { resourceCountsQuery } from "@/queries/infra";
import { namespaceListQuery } from "@/queries/cluster-lists";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Hint } from "@/ui/primitives/Hint";
import type { KindFilter } from "@/ui/resources/KindTable";
import { CronJobList, DaemonSetList, DeploymentList, JobList, StatefulSetList } from "@/ui/resources/lists/workloads";
import { PodList, ServiceList } from "@/ui/resources/lists/pods-services";
import { IngressList, NamespaceList, NetworkPolicyList, PVCList, PVList, ServiceAccountList } from "@/ui/resources/lists/network-storage";
import { ConfigMapList, EventList, LimitRangeList, ResourceQuotaList, SecretList } from "@/ui/resources/lists/config-policy";
import { GatewayList, HPAList, HTTPRouteList } from "@/ui/resources/lists/scaling-routing";
import { useSelectedInView } from "@/ui/hooks/useSelectedInView";
import { useRangeInUse } from "@/ui/shell/range-use";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/lib/paths";
import type { ListCollection } from "@/api/list-collection";
import { useCollectionView } from "@/ui/states/Collection";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { NotFoundView } from "@/ui/states/NotFoundView";
import { fill } from "@/lib/format/template";
import { notFetched } from "@/lib/view-error";
import { placeholderParams } from "@/lib/placeholder-params";

/** 没有命名空间的 K8s 类型 */
const CLUSTER_SCOPED = new Set(["persistentvolume", "namespace"]);

const LISTS: Record<string, (p: { clusterId: string; filter: KindFilter }) => React.ReactNode> = {
  deployment: DeploymentList,
  statefulset: StatefulSetList,
  daemonset: DaemonSetList,
  job: JobList,
  cronjob: CronJobList,
  hpa: HPAList,
  pod: PodList,
  service: ServiceList,
  gateway: GatewayList,
  httproute: HTTPRouteList,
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

export function ResourcesPage() {
  const kind = decodeURIComponent(useParams<{ kind: string }>().kind ?? "");
  // 占位的那一份（构建时导出的）照常画；自己的属性里才算，constructor 这类名字不是一类
  return Object.hasOwn(LISTS, kind) || kind === placeholderParams("kind")[0].kind ? <KindPage kind={kind} /> : <NotFoundView />;
}

function KindPage({ kind }: { kind: string }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const name = s.kinds[kind] ?? kind;
  useCrumbs([{ label: t.ui.shell.nav.infra, href: paths.infra() }, { label: name }]);
  // Pod 的抽屉里有跟着顶栏时间走的曲线
  useRangeInUse(kind === "pod");
  const { clusterId } = useCurrentCluster();
  const counts = useQuery(resourceCountsQuery(clusterId));
  const [text, setText] = useState("");
  const [abnormal, setAbnormal] = useState(false);
  const [namespace, setNamespace] = useState("");
  // 集群级的类（没有命名空间）不显示命名空间筛选
  const namespaced = !CLUSTER_SCOPED.has(kind);
  const namespaces = useQuery({ ...namespaceListQuery(clusterId), enabled: clusterId !== "" && namespaced });

  const current = counts.data?.sections.flatMap((sec) => sec.kinds).find((k) => k.kind === kind);
  const group = current?.group as ResourceGroup | undefined;
  // 这一类没有正常与否之分（后端给 null）时不能按「不正常的」筛
  const judged = current?.abnormal != null;
  const List = LISTS[kind];
  const strip = useSelectedInView<HTMLElement>(`${kind}/${counts.data?.sections.length ?? 0}`);
  return (
    <main className="content">
      <InfraTabs on={group ?? "workloads"} />
      <div className="c12 log-head">
        <h1>{name}</h1>
        {s.hints[kind] && <Hint>{s.hints[kind]}</Hint>}
      </div>
      <div className="res-lay c12">
        <section ref={strip} className="card kinds" aria-label={s.title}>
          {counts.isError && !counts.data && <LoadFailed query={counts} />}
          {(counts.data?.sections ?? []).map((sec) => (
            <div key={sec.key} style={{ display: "contents" }}>
              <h3>{s.sections[sec.key] ?? sec.key}</h3>
              {sec.kinds.map((k) => (
                <UiLink key={k.kind} href={paths.resources(k.kind)} className={k.kind === kind ? "on" : undefined}>
                  <span>{s.kinds[k.kind] ?? k.kind}</span>
                  <KindCount count={k.count} collection={k.collection} />
                </UiLink>
              ))}
            </div>
          ))}
        </section>
        <div className="col">
          <FilterBar
            className=""
            groups={[
              namespaced && {
                key: "namespace",
                label: s.namespaceFilter,
                value: namespace,
                options: [{ value: "", label: notFetched(namespaces) ? fill(t.ui.states.optionsFailed, { all: s.allNamespaces }) : s.allNamespaces }, ...(namespaces.data?.items ?? []).map((n) => ({ value: n.name, label: n.name }))],
                onChange: setNamespace,
                as: "select" as const,
              },
              {
                key: "state",
                label: t.ui.states.statusLabel,
                value: abnormal && judged ? "abnormal" : "",
                options: [
                  { value: "", label: s.all },
                  { value: "abnormal", label: kind === "event" ? s.warningsOnly : s.abnormal, count: judged ? (current?.abnormal ?? undefined) : undefined, disabled: current !== undefined && !judged, title: current !== undefined && !judged ? s.abnormalNone : undefined },
                ],
                onChange: (v) => setAbnormal(v !== ""),
              },
            ]}
          >
            <label className="ask-box filterbox">
              <Icon name="search" />
              <input type="text" value={text} onChange={(e) => setText(e.target.value)} placeholder={s.filter} autoComplete="off" aria-label={s.filter} />
            </label>
          </FilterBar>
          {List && <List clusterId={clusterId} filter={{ text, abnormal: abnormal && judged, namespace: namespaced ? namespace : "" }} />}
        </div>
      </div>
    </main>
  );
}

/** 左侧一类的个数：这一轮没采到的不写 0（不代表集群里没有）；沿用上次的照写个数，悬停说是哪一次采到的（都按后端给的 collection） */
function KindCount({ count, collection }: { count: number; collection: ListCollection }) {
  const { t } = useI18n();
  const view = useCollectionView(collection);
  if (collection.state === "not_collected") {
    return (
      <b className="mut2" title={view.note ?? undefined}>
        {t.ui.resources.notCollected}
      </b>
    );
  }
  return <b title={view.note ?? undefined}>{count}</b>;
}
