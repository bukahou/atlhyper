"use client";

/**
 * 顶上四个数：CPU、内存、磁盘（集群平均 / 合计）与 Pod 槽位；下面一行说总量与已申请。
 * 没有节点读数的那几个写「—」，⛔ 不写 0%；CPU 刚开始采、还算不出来时写还没有数。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { InfraSummary } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Stat } from "@/ui/primitives/layout";
import { PendingStats } from "@/ui/states/PendingStats";

const pct = (v: number) => Math.round(v).toString();
/** 一个百分数的值与单位；没有读数时是「—」、没有单位 */
const usage = (v: number | null) => (v === null ? { value: "—" } : { value: pct(v), unit: "%" });

export function InfraStats({ query }: { query: UseQueryResult<InfraSummary> }) {
  const { t } = useI18n();
  const s = t.ui.infra.stats;
  const d = query.data;
  if (!d) return <PendingStats labels={[s.cpu, s.memory, s.disk, s.pods]} error={query.error} />;
  return (
    <>
      <Stat label={s.cpu} {...usage(d.avgCpuPct)} note={d.cpuPending ? s.cpuNotYet : fill(s.cpuNote, { cores: d.capacity.cpuCores, pct: pct(d.requested.cpuPct) })} />
      <Stat label={s.memory} {...usage(d.avgMemPct)} note={fill(s.memoryNote, { total: formatBytes(d.capacity.memoryBytes, 0), pct: pct(d.requested.memoryPct) })} />
      <Stat
        label={s.disk}
        {...usage(d.diskPct)}
        note={d.capacity.diskBytes > 0 ? fill(s.diskNote, { total: formatBytes(d.capacity.diskBytes, 1) }) : undefined}
      />
      <Stat
        label={s.pods}
        value={d.pods.running}
        unit={fill(s.podsUnit, { capacity: d.pods.capacity })}
        // 页签与 Pod 列表数的是全部（含已结束的）：比在跑的多时写明差在哪
        note={d.pods.total > d.pods.running ? fill(s.podsOthers, { total: d.pods.total, finished: d.pods.finished, other: d.pods.notRunning }) : fill(s.podsNote, { max: d.pods.perNodeMax })}
      />
    </>
  );
}
