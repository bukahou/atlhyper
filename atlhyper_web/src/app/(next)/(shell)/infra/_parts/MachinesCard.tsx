"use client";

/**
 * 不在 K8s 里的机器：名字、系统、CPU、内存、磁盘、上面的脚本与容器、现在有没有声音。点一行进详情。一台都没有时说能放进来，与「加一台机器」。
 * 没有声音的 CPU、内存不写，磁盘写最后一次的（后端给）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { MachineList } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { machinesQuery } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { AddMachine } from "@/ui/machines/AddMachine";
import { machineState } from "@/ui/machines/state-text";
import { containersSummary } from "@/ui/machines/container-text";
import { scriptsSummary } from "@/ui/machines/script-text";
import { paths } from "@/ui/paths";
import { Btn, Dot, MeterValue, Tag } from "@/ui/primitives/basic";
import { Card, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function MachinesCard() {
  const { t } = useI18n();
  const s = t.ui.machines;
  const { clusterId } = useCurrentCluster();
  const query = useQuery(machinesQuery(clusterId));
  const canAdd = useCan()("clusters.manage");
  const [adding, setAdding] = useState(false);
  const list = query.data;
  const count = !list || list.machines.length === 0 ? "" : fill(list.silent > 0 ? s.countSilent : s.count, { n: list.machines.length, silent: list.silent });
  return (
    <Card
      title={s.title}
      className="c12"
      aside={
        <span className="row wrap">
          {count}
          {canAdd ? <Btn small icon="plus" onClick={() => setAdding(true)} disabled={clusterId === ""}>{s.add}</Btn> : <LockedAction need="clusters.manage">{s.add}</LockedAction>}
        </span>
      }
    >
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.machines.length === 0 && d.intake === "ready"} empty={s.empty}>
        {(d) => <Machines list={d} />}
      </QueryBlock>
      {adding && <AddMachine clusterId={clusterId} onClose={() => setAdding(false)} />}
    </Card>
  );
}

function Machines({ list }: { list: MachineList }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const now = useNow();
  const usage = (value: number | null, tone: "" | "warn" | "crit" = "") => (value === null ? s.noReading : <MeterValue value={value} tone={tone}>{Math.round(value)}%</MeterValue>);
  return (
    <>
      {list.intake !== "ready" && <div className="card-bd"><Note tone="warn">{s.intake[list.intake]}</Note></div>}
      {list.machines.length > 0 && (
        <Table
          label={s.title}
          columns={[
            { key: "machine", header: s.cols.machine, width: "minmax(120px,1fr)" },
            { key: "os", header: s.cols.os, width: "minmax(130px,1.2fr)" },
            { key: "cpu", header: s.cols.cpu, width: "minmax(100px,1fr)" },
            { key: "memory", header: s.cols.memory, width: "minmax(100px,1fr)" },
            { key: "disk", header: s.cols.disk, width: "minmax(100px,1fr)" },
            { key: "scripts", header: s.scripts.title, width: "minmax(110px,1fr)" },
            { key: "containers", header: s.containers.title, width: "minmax(96px,1fr)" },
            { key: "status", header: s.cols.status, width: "minmax(170px,auto)", align: "right" },
          ]}
          rows={list.machines.map((m) => {
            const state = machineState(m, now, t);
            const short = (said: ReturnType<typeof scriptsSummary>) => (said === null ? s.noReading : said.tone === "" ? <span className="mut2">{said.text}</span> : <Tag tone={said.tone}>{said.text}</Tag>);
            const look = state.tone === "warn" || state.tone === "crit" ? state.tone : "";
            return {
              key: m.id,
              href: paths.machine(m.name),
              cells: {
                machine: <span className="nm"><Dot tone={state.tone} /><b>{m.name}</b></span>,
                os: <span className="mut2">{m.os || s.noReading}</span>,
                cpu: usage(m.cpuPct),
                memory: usage(m.memoryPct, m.status.code === "memory_tight" ? look : ""),
                disk: usage(m.diskPct, m.status.code === "disk" ? look : ""),
                scripts: short(scriptsSummary(m, t)),
                containers: short(containersSummary(m, t)),
                status: <Tag tone={state.tone === "ok" ? "" : state.tone}>{state.text}</Tag>,
              },
            };
          })}
        />
      )}
    </>
  );
}
