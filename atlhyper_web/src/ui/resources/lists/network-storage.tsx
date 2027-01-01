"use client";

/**
 * 网络、存储与身份几类的清单：Ingress、NetworkPolicy、PersistentVolume、PersistentVolumeClaim、ServiceAccount、Namespace。
 * Ingress、PV、PVC 的状态由后端判（status），其余几类没有正常与否之分，名字前不带颜色（⛔ 前端不自己判）。
 * K8s 的枚举值（阶段、回收策略、访问方式）按语言文件写成话，认不得的照原样显示。
 */
import { useQuery } from "@tanstack/react-query";
import type { IngressItem, NamespaceItem } from "@/types/cluster";
import type { NetworkPolicyItem } from "@/api/network-policy";
import type { PVItem } from "@/api/pv";
import type { PVCItem } from "@/api/pvc";
import type { ServiceAccountItem } from "@/api/service-account";
import { useI18n } from "@/i18n/context";
import { ingressListQuery, namespaceListQuery } from "@/queries/cluster-lists";
import { networkPolicyListQuery, serviceAccountListQuery } from "@/queries/cluster-policy";
import { pvcListQuery, pvListQuery } from "@/queries/cluster-storage";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { CollectedCount } from "@/ui/states/Collection";
import { KindTable, toneOf, type KindFilter } from "../KindTable";
import { statusTag, type ResourceTexts } from "./status";

type Props = { clusterId: string; filter: KindFilter };
const mut = (v: string) => <span className="mut2">{v}</span>;
const mono = (v: string) => <span className="mono clip" title={v || undefined}>{v}</span>;
const num = (v: number) => <span className="num">{v}</span>;
const NAME = { key: "name", width: "minmax(150px,1.3fr)" } as const;
const NS = { key: "namespace", width: "120px" } as const;

const accessModes = (modes: string[], s: ResourceTexts) => modes.map((m) => s.accessMode[m] ?? m).join(s.change.listSeparator);

function useS() {
  const { t } = useI18n();
  return t.ui.resources;
}

export function IngressList({ clusterId, filter }: Props) {
  const s = useS();
  const query = useQuery(ingressListQuery(clusterId));
  return (
    <KindTable<IngressItem>
      kind="ingress"
      title={s.kinds.ingress}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.host },
        { ...NS, header: s.cols.namespace },
        { key: "path", header: s.cols.path, width: "minmax(80px,1fr)" },
        { key: "backend", header: s.cols.backend, width: "minmax(130px,1.2fr)" },
        { key: "https", header: s.cols.https, width: "64px", align: "right" },
        { key: "state", header: "", width: "minmax(110px,1fr)", align: "right" },
      ]}
      toRow={(i) => ({
        key: `${i.namespace}/${i.name}/${i.host}/${i.path}`,
        ref: { namespace: i.namespace, name: i.name },
        name: i.host || i.name,
        tone: toneOf(i.status.tone),
        cells: { namespace: mut(i.namespace), path: mono(i.path || "/"), backend: mono(`${i.serviceName}:${i.servicePort}`), https: i.tls ? s.yes : s.no, state: statusTag("ingress", i.status, s) },
      })}
    />
  );
}

export function NetworkPolicyList({ clusterId, filter }: Props) {
  const s = useS();
  const query = useQuery(networkPolicyListQuery(clusterId));
  return (
    <KindTable<NetworkPolicyItem>
      kind="networkpolicy"
      title={s.kinds.networkpolicy}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "selector", header: s.cols.selector, width: "minmax(130px,1.2fr)" },
        { key: "ingressRules", header: s.cols.ingressRules, width: "72px", align: "right" },
        { key: "egressRules", header: s.cols.egressRules, width: "72px", align: "right" },
      ]}
      toRow={(n) => ({
        key: `${n.namespace}/${n.name}`,
        ref: { namespace: n.namespace, name: n.name },
        name: n.name,
        tone: "",
        cells: { namespace: mut(n.namespace), selector: mono(n.podSelector || s.allPods), ingressRules: num(n.ingressRuleCount), egressRules: num(n.egressRuleCount) },
      })}
    />
  );
}

export function PVList({ clusterId, filter }: Props) {
  const s = useS();
  const query = useQuery(pvListQuery(clusterId));
  return (
    <KindTable<PVItem>
      kind="persistentvolume"
      title={s.kinds.persistentvolume}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { key: "capacity", header: s.cols.capacity, width: "72px", align: "right" },
        { key: "accessModes", header: s.cols.accessModes, width: "minmax(100px,1fr)" },
        { key: "reclaim", header: s.cols.reclaim, width: "80px" },
        { key: "storageClass", header: s.cols.storageClass, width: "minmax(100px,1fr)" },
        { key: "phase", header: s.cols.phase, width: "120px", align: "right" },
      ]}
      toRow={(p) => ({
        key: p.name,
        ref: { namespace: "", name: p.name },
        name: p.name,
        tone: toneOf(p.status.tone),
        cells: { capacity: mono(p.capacity), accessModes: <span>{accessModes(p.accessModes, s)}</span>, reclaim: mut(s.reclaim[p.reclaimPolicy] ?? p.reclaimPolicy), storageClass: mono(p.storageClass || s.none), phase: statusTag("persistentvolume", p.status, s) },
      })}
    />
  );
}

export function PVCList({ clusterId, filter }: Props) {
  const s = useS();
  const query = useQuery(pvcListQuery(clusterId));
  return (
    <KindTable<PVCItem>
      kind="persistentvolumeclaim"
      title={s.kinds.persistentvolumeclaim}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "requested", header: s.cols.requested, width: "72px", align: "right" },
        { key: "actual", header: s.cols.actual, width: "72px", align: "right" },
        { key: "storageClass", header: s.cols.storageClass, width: "minmax(100px,1fr)" },
        { key: "phase", header: s.cols.phase, width: "96px", align: "right" },
      ]}
      toRow={(p) => ({
        key: `${p.namespace}/${p.name}`,
        ref: { namespace: p.namespace, name: p.name },
        name: p.name,
        tone: toneOf(p.status.tone),
        cells: { namespace: mut(p.namespace), requested: mono(p.requestedCapacity || s.none), actual: mono(p.actualCapacity || s.none), storageClass: mono(p.storageClass || s.none), phase: statusTag("persistentvolumeclaim", p.status, s) },
      })}
    />
  );
}

export function ServiceAccountList({ clusterId, filter }: Props) {
  const s = useS();
  const { t } = useI18n();
  const now = useNow(60_000);
  const query = useQuery(serviceAccountListQuery(clusterId));
  return (
    <KindTable<ServiceAccountItem>
      kind="serviceaccount"
      title={s.kinds.serviceaccount}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "secrets", header: s.cols.secrets, width: "56px", align: "right" },
        { key: "automount", header: s.cols.automount, width: "96px", align: "right" },
        { key: "created", header: s.cols.created, width: "100px", align: "right" },
      ]}
      toRow={(a) => ({
        key: `${a.namespace}/${a.name}`,
        ref: { namespace: a.namespace, name: a.name },
        name: a.name,
        tone: "",
        cells: {
          namespace: mut(a.namespace),
          secrets: num(a.secretsCount),
          automount: a.automountServiceAccountToken === false ? s.no : s.yes,
          created: <span className="num">{shortDateTime(a.createdAt, now) || t.ui.resources.none}</span>,
        },
      })}
    />
  );
}

export function NamespaceList({ clusterId, filter }: Props) {
  const s = useS();
  const now = useNow(60_000);
  const query = useQuery(namespaceListQuery(clusterId));
  // Pod 数是从 Pod 这一类数的：那一类没采到 / 沿用上次时列上照它标（后端随清单给）
  const pods = query.data?.countCollection.pods;
  const podsMarked = pods !== undefined && pods.state !== "collected";
  return (
    <KindTable<NamespaceItem>
      kind="namespace"
      title={s.kinds.namespace}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { key: "phase", header: s.cols.phase, width: "80px" },
        { key: "pods", header: s.cols.pods, width: podsMarked ? "96px" : "56px", align: "right" },
        { key: "labels", header: s.cols.labels, width: "56px", align: "right" },
        { key: "created", header: s.cols.created, width: "100px", align: "right" },
      ]}
      toRow={(n) => ({
        key: n.name,
        ref: { namespace: "", name: n.name },
        name: n.name,
        tone: "",
        cells: { phase: mut(s.nsPhase[n.status] ?? n.status), pods: <CollectedCount collection={pods}>{num(n.podCount)}</CollectedCount>, labels: num(n.labelCount), created: <span className="num">{shortDateTime(n.createdAt, now) || s.none}</span> },
      })}
    />
  );
}
