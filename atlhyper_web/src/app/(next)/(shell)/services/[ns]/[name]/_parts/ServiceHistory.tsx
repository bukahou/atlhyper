"use client";

/** 选了 90 天、1 年，或自己选的一段早到接口已经没有数时的几张图：由主控存着的历史给；那一段其实还现查得到时照平时的三张画 */
import { useQuery } from "@tanstack/react-query";
import type { ServiceDetailView } from "@/api/observe-services";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { serviceHistoryQuery } from "@/queries/services";
import { isLongPreset, type LongUiRange } from "@/ui/hooks/useUiRange";
import { useIdentity } from "@/ui/identity/useIdentity";
import { historySpan } from "@/ui/infra/chart-span";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ServiceChartsWithReleases } from "./ServiceReleases";
import { StoredServiceCharts } from "./StoredServiceCharts";

export function ServiceHistoryCharts({ detail, env, range }: { detail: ServiceDetailView; env: string | undefined; range: LongUiRange }) {
  const { clusterId } = useCurrentCluster();
  const { color } = useIdentity()(detail.service);
  const query = useQuery(serviceHistoryQuery(clusterId, detail.service.name, historySpan(range), { namespace: detail.service.namespace, env }));
  const history = query.data;
  if (!history) return <Card className="c12"><QueryBlock query={query} requireCluster>{() => null}</QueryBlock></Card>;
  if (history.source !== "stored") return <ServiceChartsWithReleases detail={detail} />;
  // 发布的前后对比只取得到最近一段：90 天、1 年的图上不标，免得像是只有最近发布过
  return isLongPreset(range) ? <StoredServiceCharts history={history} color={color} /> : <ServiceChartsWithReleases detail={detail} history={history} />;
}
