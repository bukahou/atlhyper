"use client";

/**
 * 抽屉正文：按类型取那一类的详情接口，交给那一类的块渲染。对象已经不在（404 not_found）时说明它不在了。
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import type { DetailKind, ResourceDetails } from "@/api/resource-detail";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { viewErrorCode } from "@/lib/view-error";
import { resourceDetailQuery } from "@/queries/resource-detail";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { PodBody } from "./pod";
import { CronJobBody, DaemonSetBody, DeploymentBody, JobBody, StatefulSetBody } from "./workloads";
import { IngressBody, NetworkPolicyBody, PVBody, PVCBody, ServiceBody } from "./network";
import { ConfigMapBody, LimitRangeBody, NamespaceBody, ResourceQuotaBody, SecretBody, ServiceAccountBody } from "./config";

interface Target {
  namespace: string;
  name: string;
}

function Detail<K extends DetailKind>({ kind, target, render }: { kind: K; target: Target; render: (x: ResourceDetails[K]) => ReactNode }) {
  const { t } = useI18n();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(resourceDetailQuery(clusterId, kind, target));
  if (query.isError && viewErrorCode(query.error) === "not_found") return <p className="sm mut2">{t.ui.resources.detail.gone}</p>;
  return (
    <QueryBlock signal="k8s" query={query} requireCluster skeletonLines={6}>
      {(x) => render(x)}
    </QueryBlock>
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
