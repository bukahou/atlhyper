"use client";

/**
 * 设置 · 集群 · 外面的机器：每台一行，谁什么时候登记的、令牌换过没有、收什么、上面的 Agent 是哪一版、最近一次数据，右边「⋯」管理。
 * 与本页其余部分同一个权限（clusters.manage）：没有时用演示数据，按钮锁定。集群默认顶栏当前的那一个。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ClusterRegistryItem } from "@/api/cluster-registry";
import type { Machine, MachineList } from "@/api/machines";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { MOCK_MACHINES } from "@/mock/machines";
import { machinesQuery } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { ago, shortDate } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { collectText } from "@/ui/machines/collect-text";
import { AddMachine } from "@/ui/machines/AddMachine";
import { useMachineMenu } from "@/ui/machines/MachineMenu";
import { programText } from "@/ui/machines/program-text";
import { useUpdateProgram } from "@/ui/machines/UpdateProgram";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ProgramUpdates } from "./ProgramUpdates";

export function MachinesSection({ clusters, real }: { clusters: ClusterRegistryItem[]; real: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const { clusterId: current } = useCurrentCluster();
  const [picked, setPicked] = useState("");
  const [adding, setAdding] = useState(false);
  const ids = clusters.map((c) => c.clusterId);
  const clusterId = ids.includes(picked) ? picked : ids.includes(current) ? current : (ids[0] ?? "");
  const query = useQuery(machinesQuery(real ? clusterId : ""));
  const shown = real ? query.data : MOCK_MACHINES;

  const aside = (
    <span className="row wrap">
      {shown && shown.machines.length > 0 && <span>{fill(s.count, { n: shown.machines.length })}</span>}
      {clusters.length > 1 && (
        <select className="input sel" value={clusterId} onChange={(e) => setPicked(e.target.value)} aria-label={s.settings.cluster}>
          {clusters.map((c) => <option key={c.clusterId} value={c.clusterId}>{c.name || c.clusterId}</option>)}
        </select>
      )}
      {real ? <Btn small icon="plus" disabled={clusterId === ""} onClick={() => setAdding(true)}>{s.add}</Btn> : <LockedAction need="clusters.manage">{s.add}</LockedAction>}
    </span>
  );
  const body = (list: MachineList) => (
    <>
        <div className="card-bd">
          {list.intake !== "ready" && <Note tone="warn">{s.intake[list.intake]}</Note>}
          {list.machines.length > 0 && <ProgramUpdates updates={list.updates} clusterId={clusterId} real={real} />}
        </div>
        {list.machines.length === 0 ? <div className="empty">{s.settings.empty}</div> : <Machines machines={list.machines} carried={list.updates.carried} clusterId={clusterId} real={real} />}
    </>
  );
  return (
    <Card title={s.settings.title} aside={<>{aside}<Hint>{s.settings.lead}</Hint></>}>
      {!real ? body(MOCK_MACHINES) : clusterId === "" ? <div className="card-bd"><p className="sm mut">{s.settings.lead}</p></div> : <QueryBlock query={query}>{body}</QueryBlock>}
      {adding && <AddMachine clusterId={clusterId} onClose={() => setAdding(false)} />}
    </Card>
  );
}

function Machines({ machines, carried, clusterId, real }: { machines: Machine[]; carried: string; clusterId: string; real: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines.settings;
  const now = useNow();
  const { menu, dialogs } = useMachineMenu(clusterId);
  const { button, dialog } = useUpdateProgram(carried);
  return (
    <>
      {dialogs}
      {dialog}
      <Table
        label={s.title}
        stack
        columns={[
          // 登记与令牌写在名字下面：单独一列时最右边的「…」要横着滚才看得到
          { key: "machine", header: s.cols.machine, width: "minmax(150px,1.3fr)", wrap: true },
          { key: "last", header: s.cols.last, width: "minmax(100px,.7fr)" },
          { key: "collect", header: t.ui.machines.collect.title, width: "minmax(150px,1.5fr)", wrap: true },
          { key: "program", header: t.ui.machines.program.title, width: "minmax(150px,1.3fr)", wrap: true },
          { key: "more", header: s.cols.more, width: "44px", align: "right" },
        ]}
        rows={machines.map((m) => {
          const date = shortDate(m.createdAt, now);
          const program = programText(m, carried, now, t);
          return {
            key: m.id,
            cells: {
              machine: (
                <span className="two">
                  <span className="row wrap"><b>{m.name}</b>{m.sometimesOff && <Tag line>{s.sometimesOff}</Tag>}</span>
                  <small>{m.createdBy ? fill(s.addedBy, { date, who: m.createdBy }) : fill(s.added, { date })}</small>
                  {m.tokenIssuedAt !== m.createdAt && <small>{fill(s.rotated, { date: shortDate(m.tokenIssuedAt, now) })}</small>}
                </span>
              ),
              collect: (
                <span className="two">
                  <span>{collectText(m.collect, t)}</span>
                  {m.outdated && <small className="t-warn">{t.ui.machines.collect.outdated}</small>}
                </span>
              ),
              program: (
                <span className="two">
                  <span className="mono">{program.version}</span>
                  {program.line && <small className={program.tone === "warn" ? "t-warn" : undefined}>{program.line}</small>}
                  {real && m.program.canUpdate && <span>{button(m)}</span>}
                </span>
              ),
              last: <span className="mut2">{ago(m.lastSeenAt, now, t.ui.time.ago) || s.never}</span>,
              more: real ? menu(m) : null,
            },
          };
        })}
      />
    </>
  );
}
