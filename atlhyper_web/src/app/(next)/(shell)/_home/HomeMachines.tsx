"use client";

/** 总览上的机器：K8s 节点与不在 K8s 里的机器一张表，有问题的在前（后端排）。没有读数的写短横，不写 0 */
import { useQuery } from "@tanstack/react-query";
import type { HomeMachine } from "@/api/overview";
import { useI18n } from "@/i18n/context";
import { homeMachinesQuery } from "@/queries/overview";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { volumeText } from "@/ui/infra/disk-text";
import { healthNoteText } from "@/ui/infra/health-text";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Meter, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 最多列几台：有问题的在前，其余到节点页看 */
const SHOWN = 10;

export function HomeMachines({ clusterId, className }: { clusterId: string; className: string }) {
  const { t } = useI18n();
  const h = t.ui.home.machines;
  const now = useNow(60_000);
  const query = useQuery(homeMachinesQuery(clusterId));
  const total = query.data?.machines.length ?? 0;
  // 哪一样吃紧，颜色标在哪一样上
  const toneFor = (m: HomeMachine, code: string): Tone => (m.status.code === code && (m.status.tone === "warn" || m.status.tone === "crit") ? m.status.tone : "");
  const meter = (pct: number | null, tone: Tone = "", none = "—") => (pct === null ? <span className="mut2">{none}</span> : <span className="home-m"><Meter value={pct} tone={tone} /><em className={tone || undefined}>{Math.round(pct)}%</em></span>);
  // 名字下面那一行：没有声音了，盘或内存要坏了，系统盘之外的哪一块盘要注意，或连接跟踪表快满、没在对时
  const noteOf = (m: HomeMachine) => {
    if (m.silentSince) return <span className={m.state === "silent" ? "warn" : "mut2"}>{fill(m.state === "off" ? h.off : h.silent, { at: shortDateTime(m.silentSince, now) })}</span>;
    const volume = m.namedVolume;
    if (m.health && !(volume?.tone === "crit" && m.health.finding.tone !== "crit")) return <span className={m.health.finding.tone === "crit" ? "crit" : "warn"}>{healthNoteText(m.health, t)}</span>;
    if (m.namedVolume) return <span className={m.namedVolume.tone === "crit" ? "crit" : "warn"}>{volumeText(m.namedVolume, t.ui.infra.node.disks)}</span>;
    if (m.system.length > 0) return <span className={m.system.some((x) => x.tone === "crit") ? "crit" : "warn"}>{m.system.map((x) => t.ui.infra.nodes.status[x.code] ?? x.code).join(t.ui.join.clause)}</span>;
    return undefined;
  };
  return (
    <Card title={h.title} aside={<UiLink href={paths.infra()}>{total > SHOWN ? fill(h.some, { shown: SHOWN, n: total }) : h.all}</UiLink>} className={className}>
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(d) => d.machines.length === 0 && !d.nodesMissing} empty={h.empty}>
        {(d) => (
          <>
            {d.nodesMissing && <p className="g-li"><LoadFailed query={query} line what={h.nodesMissing} /></p>}
            {total > 0 && (
              <Table
                ownPhone
                label={h.title}
                dense
                columns={[
                  { key: "name", header: h.machine, width: "minmax(120px,1.3fr)" },
                  { key: "cpu", header: "CPU", width: "minmax(76px,1fr)" },
                  { key: "memory", header: h.memory, width: "minmax(76px,1fr)" },
                  { key: "disk", header: t.ui.infra.node.gauges.names.disk, width: "minmax(76px,1fr)" },
                ]}
                rows={d.machines.slice(0, SHOWN).map((m) => ({
                  key: `${m.outside}/${m.name}`,
                  href: m.outside ? paths.machine(m.name) : paths.node(m.name),
                  note: noteOf(m),
                  cells: {
                    name: <span className="home-app"><b>{m.name}</b>{m.outside && <span className="env">{h.outside}</span>}</span>,
                    cpu: meter(m.cpuPct, "", m.cpuPending ? t.ui.infra.nodes.notYet : undefined),
                    memory: meter(m.memoryPct, toneFor(m, "memory_tight")),
                    disk: meter(m.diskPct, m.diskTone === "warn" || m.diskTone === "crit" ? m.diskTone : ""),
                  },
                }))}
              />
            )}
          </>
        )}
      </QueryBlock>
    </Card>
  );
}
