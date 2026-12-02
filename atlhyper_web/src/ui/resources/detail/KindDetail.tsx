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
    <QueryBlock query={query} requireCluster skeletonLines={6}>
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
  }
}
