"use client";

/**
 * Pod 资源曲线的一张卡片（服务详情的「Pod 资源」、资源抽屉里单个 Pod 的曲线共用）：标题、标题下那句与右上角的数（podseries.ts）、
 * 虚线是每个 Pod 的上限（后端给，没设时不画）；CPU 图下面写这段时间里被限流的情况（throttling.ts）。数据经 Agent 取 kubelet 统计；没有数据、取数失败时照样占位并写明。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { PodSeriesMetric, PodSeriesView } from "@/api/pod-series";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { podSeriesHeadline, podSeriesLine, type PodSeriesScope } from "./podseries";
import { throttlingLines } from "./throttling";
import { ChartCard, TimeChart } from "./TimeChart";

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/** 核数：不到 1 核写毫核（K8s 的写法），否则保留两位 */
const coresText = (v: number, cores: string) => (v < 1 ? `${Math.round(v * 1000)}m` : fill(cores, { n: Math.round(v * 100) / 100 }));

export function PodSeriesCard({ query, metric, scope, className }: { query: UseQueryResult<PodSeriesView>; metric: PodSeriesMetric; scope: PodSeriesScope; className?: string }) {
  const { t } = useI18n();
  const noTelemetry = useNoTelemetry(); // 曲线来自采集器抓的 kubelet 统计
  const p = t.ui.podSeries;
  const title = metric === "cpu" ? p.cpu : p.memory;
  const format = metric === "cpu" ? (v: number) => coresText(v, p.cores) : (v: number) => formatBytes(v, 0);
  const head = podSeriesHeadline(query.data, scope, p, format, clock);
  return (
    <ChartCard className={className} title={title} sub={head.sub} value={head.value}>
      {noTelemetry ? (
        <NoTelemetry />
      ) : (
        <QueryBlock query={query} requireCluster>
          {(v) => (
            <>
              <TimeChart
                points={podSeriesLine(v, scope)}
                format={format}
                label={title}
                empty={scope === "pod" ? p.podEmpty : p.empty}
                refLine={v.limit !== null ? { value: v.limit, label: fill(p.limit, { value: format(v.limit) }) } : undefined}
                scale={metric === "cpu" ? "decimal" : "binary"}
              />
              {throttlingLines(v.throttling, scope, p).map((line) => (
                <p key={line.text} className={`sm ${line.warn ? "t-warn" : "mut"}`}>
                  {line.text}
                </p>
              ))}
            </>
          )}
        </QueryBlock>
      )}
    </ChartCard>
  );
}
