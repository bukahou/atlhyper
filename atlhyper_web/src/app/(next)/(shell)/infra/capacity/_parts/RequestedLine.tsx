"use client";

/** 整个集群的内存已经申请掉多少：再往上加新的工作负载，看的是这个数 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

export function RequestedLine({ summary }: { summary: CapacityForecastList["summary"] }) {
  const s = useI18n().t.ui.capacity;
  if (summary.requestedPct === null) return null;
  return <p className="cap-req">{fill(s.requested, { pct: Math.round(summary.requestedPct), total: formatBytes(summary.allocatableBytes, 0), used: formatBytes(summary.requestedBytes, 0) })}</p>;
}
