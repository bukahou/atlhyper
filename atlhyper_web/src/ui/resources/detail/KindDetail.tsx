"use client";

/**
 * 抽屉正文：按类型取那一类的详情接口，交给那一类的块渲染。
 * 对象已经不在（404 not_found）时说明它不在了；这一类这一轮没采到（404 not_collected）时不这么说，写最后一次采到的时刻；
 * 沿用上次时照常显示，上方标出是哪一次采到的（与清单同一个 collection；Agent 太久没上报也由它说，不另挂 K8s 新鲜度标记）。
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import type { DetailKind, ResourceDetails } from "@/api/resource-detail";
import type { ListCollection } from "@/api/list-collection";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { viewErrorCode } from "@/lib/view-error";
import { notCollectedOf, resourceDetailQuery } from "@/queries/resource-detail";
import { shortDateTime } from "@/lib/format/time";
import { CollectedBody, useCollectionView } from "@/ui/states/Collection";
import { detailMissingText } from "@/ui/states/collection";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { PodBody } from "./pod";
import { CronJobBody, DaemonSetBody, DeploymentBody, JobBody, StatefulSetBody } from "./workloads";
import { IngressBody, NetworkPolicyBody, PVBody, PVCBody, ServiceBody } from "./network";
import { ConfigMapBody, LimitRangeBody, NamespaceBody, ResourceQuotaBody, SecretBody, ServiceAccountBody } from "./config";
import { OwnerCollection } from "./Related";

interface Target {
  namespace: string;
  name: string;
}

function Detail<K extends DetailKind>({ kind, target, render }: { kind: K; target: Target; render: (x: ResourceDetails[K]) => ReactNode }) {
  const { t } = useI18n();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(resourceDetailQuery(clusterId, kind, target));
  if (query.isError && viewErrorCode(query.error) === "not_found") return <p className="sm mut2">{t.ui.resources.detail.gone}</p>;
  const missing = query.isError ? notCollectedOf(query.error) : null;
  if (missing) return <p className="sm mut2">{detailMissingText(missing, t.ui.states.collection, (iso) => shortDateTime(iso, new Date()))}</p>;
  return (
    <QueryBlock query={query} requireCluster skeletonLines={6}>
      {(x) => <Collected collection={x.collection}>{render(x.item)}</Collected>}
    </QueryBlock>
  );
}

/** 沿用上次时内容变淡、上方写一句是哪一次采到的；这一轮采到时原样。各节关联资源据它不重复同一句 */
function Collected({ collection, children }: { collection: ListCollection; children: ReactNode }) {
  return (
    <OwnerCollection.Provider value={collection}>
      <CollectedBody view={useCollectionView(collection)}>{children}</CollectedBody>
    </OwnerCollection.Provider>
  );
}

export function KindDetail({ kind, target }: { kind: DetailKind; target: Target }) {
  switch (kind) {
    case "deployment":
      return <Detail kind="deployment" target={target} render={(x) => <DeploymentBody x={x} />} />;
    case "statefulset":
      return <Detail kind="statefulset" target={target} render={(x) => <StatefulSetBody x={x} />} />;
    case "daemonset":
      return <Detail kind="daemonset" target={target} render={(x) => <DaemonSetBody x={x} />} />;
    case "job":
      return <Detail kind="job" target={target} render={(x) => <JobBody x={x} />} />;
    case "cronjob":
      return <Detail kind="cronjob" target={target} render={(x) => <CronJobBody x={x} />} />;
    case "pod":
      return <Detail kind="pod" target={target} render={(x) => <PodBody x={x} />} />;
    case "service":
      return <Detail kind="service" target={target} render={(x) => <ServiceBody x={x} />} />;
    case "ingress":
      return <Detail kind="ingress" target={target} render={(x) => <IngressBody x={x} />} />;
    case "networkpolicy":
      return <Detail kind="networkpolicy" target={target} render={(x) => <NetworkPolicyBody x={x} />} />;
    case "persistentvolume":
      return <Detail kind="persistentvolume" target={target} render={(x) => <PVBody x={x} />} />;
    case "persistentvolumeclaim":
      return <Detail kind="persistentvolumeclaim" target={target} render={(x) => <PVCBody x={x} />} />;
    case "configmap":
      return <Detail kind="configmap" target={target} render={(x) => <ConfigMapBody x={x} />} />;
    case "secret":
      return <Detail kind="secret" target={target} render={(x) => <SecretBody x={x} />} />;
    case "serviceaccount":
      return <Detail kind="serviceaccount" target={target} render={(x) => <ServiceAccountBody x={x} />} />;
    case "resourcequota":
      return <Detail kind="resourcequota" target={target} render={(x) => <ResourceQuotaBody x={x} />} />;
    case "limitrange":
      return <Detail kind="limitrange" target={target} render={(x) => <LimitRangeBody x={x} />} />;
    case "namespace":
      return <Detail kind="namespace" target={target} render={(x) => <NamespaceBody x={x} />} />;
  }
}
