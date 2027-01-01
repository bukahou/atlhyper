"use client";

/**
 * Pod 资源曲线的一格（服务详情的「Pod 资源」、资源抽屉里单个 Pod 的曲线共用）：右上角的数与标题下那句见 podseries.ts、
 * 虚线是每个 Pod 的上限（后端给，没设时不画）；CPU 图下面写这段时间里被限流的情况（throttling.ts）。数据经 Agent 取 kubelet 统计；没有数据、取数失败时照样占位并写明。
 */
import { useMemo } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { PodSeriesMetric, PodSeriesView } from "@/api/pod-series";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Tile } from "@/ui/infra/Tile";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { AreaChart } from "./AreaChart";
import { PLOT_HEIGHT, PlotValue } from "./PlotTile";
import { podSeriesHeadline, podSeriesLine, type PodSeriesScope } from "./podseries";
import { throttlingLines } from "./throttling";

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/** 核数：不到 1 核写毫核（K8s 的写法），否则保留两位 */
const coresText = (v: number, cores: string) => (v < 1 ? `${Math.round(v * 1000)}m` : fill(cores, { n: Math.round(v * 100) / 100 }));

interface Props {
  query: UseQueryResult<PodSeriesView>;
  metric: PodSeriesMetric;
  scope: PodSeriesScope;
}

export function PodSeriesCard({ query, metric, scope }: Props) {
  const { t } = useI18n();
  const noTelemetry = useNoTelemetry(); // 曲线来自采集器抓的 kubelet 统计
  const p = t.ui.podSeries;
  const title = metric === "cpu" ? p.cpu : p.memory;
  const format = metric === "cpu" ? (n: number) => coresText(n, p.cores) : (n: number) => formatBytes(n, 0);
  const head = podSeriesHeadline(query.data, scope, p, format, clock);
  const layers = useMemo(() => [{ key: "pod", points: query.data ? podSeriesLine(query.data, scope) : [] }], [query.data, scope]);
  return (
    <Tile className="plot" title={title} aside={<PlotValue layers={layers} format={format} value={head.value} />}>
      {noTelemetry ? (
        <NoTelemetry />
      ) : (
        <QueryBlock query={query} requireCluster>
          {(v) => (
            <>
              <p className="lg">
                {head.sub && <span>{head.sub}</span>}
                {v.limit !== null && <span className="target-key"><i />{fill(p.limit, { value: format(v.limit) })}</span>}
              </p>
              <AreaChart
                layers={layers}
                label={title}
                format={format}
                refValue={v.limit ?? undefined}
                scale={metric === "cpu" ? "decimal" : "binary"}
                height={PLOT_HEIGHT}
                empty={scope === "pod" ? p.podEmpty : p.empty}
              />
              {throttlingLines(v.throttling, scope, p).map((line) => (
                <p key={line.text} className={`plot-say ${line.warn ? "t-warn" : "mut"}`}>
                  {line.text}
                </p>
              ))}
            </>
          )}
        </QueryBlock>
      )}
    </Tile>
  );
}
