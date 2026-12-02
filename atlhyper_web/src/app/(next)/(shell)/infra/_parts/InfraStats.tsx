"use client";

/**
 * 顶上四个数：CPU、内存、磁盘（集群平均 / 合计）与 Pod 槽位；下面一行说总量与已申请。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { InfraSummary } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { Skeleton } from "@/ui/primitives/basic";
import { Stat } from "@/ui/primitives/layout";

const pct = (v: number) => Math.round(v).toString();

export function InfraStats({ query }: { query: UseQueryResult<InfraSummary> }) {
  const { t } = useI18n();
  const s = t.ui.infra.stats;
  const d = query.data;
  if (!d) {
    const loading = <Skeleton width="40%" />;
    return (
      <>
        <Stat label={s.cpu} value={loading} />
        <Stat label={s.memory} value={loading} />
        <Stat label={s.disk} value={loading} />
        <Stat label={s.pods} value={loading} />
      </>
    );
  }
  return (
    <>
      <Stat label={s.cpu} value={pct(d.avgCpuPct)} unit="%" note={fill(s.cpuNote, { cores: d.capacity.cpuCores, pct: pct(d.requested.cpuPct) })} />
      <Stat label={s.memory} value={pct(d.avgMemPct)} unit="%" note={fill(s.memoryNote, { total: formatBytes(d.capacity.memoryBytes, 0), pct: pct(d.requested.memoryPct) })} />
      <Stat
        label={s.disk}
        value={d.diskPct === null ? "—" : pct(d.diskPct)}
        unit={d.diskPct === null ? undefined : "%"}
        note={d.capacity.diskBytes > 0 ? fill(s.diskNote, { total: formatBytes(d.capacity.diskBytes, 1) }) : undefined}
      />
      <Stat label={s.pods} value={d.pods.running} unit={fill(s.podsUnit, { capacity: d.pods.capacity })} note={fill(s.podsNote, { max: d.pods.perNodeMax })} />
    </>
  );
}
