"use client";

/** 机器自己的情况：大小、系统、内核、硬件有没有要注意的、开机多久、最近一次数据、收什么、什么时候登记的、平时会不会关机，上面的 Agent 是哪一版。取不到的不写 */
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachineDetail } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { hardwarePart, hardwareSymptom } from "@/ui/infra/hardware-text";
import { ago, shortDate, spanText } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { collectText } from "@/ui/machines/collect-text";
import { Card, Kv } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ChangeCollect } from "@/ui/machines/ChangeCollect";
import { programText } from "@/ui/machines/program-text";
import { useUpdateProgram } from "@/ui/machines/UpdateProgram";
import { NodeNics } from "@/ui/infra/NodeNics";
import { useCan } from "@/hooks/useCan";

/** wide：没有过「没有声音」，旁边没有那张表，铺满整行分两列 */
export function MachineAbout({ query, carried, wide }: { query: UseQueryResult<MachineDetail>; carried: string; wide: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const now = useNow();
  const none = s.noReading;
  return (
    <Card title={s.page.machineTitle} className={wide ? "c12 about-wide" : "c4"}>
      <QueryBlock query={query}>
        {({ machine: m, node, hardware }) => (
          <div className="card-bd">
            <Kv
              rows={([
                [s.page.rows.cpu, m.cpuCores > 0 ? fill(s.page.cpuValue, { cores: m.cpuCores }) : none],
                [s.page.rows.memory, m.memoryBytes > 0 ? formatBytes(m.memoryBytes, 0) : none],
                [s.page.rows.model, m.model || none],
                [s.page.rows.os, m.os || none],
                [s.page.rows.kernel, node?.kernel || none],
                [s.page.rows.hardware, hardware.checks === 0 ? none : hardware.issues.length === 0 ? fill(s.page.hardwareGood, { checks: hardware.checks }) : <HardwareIssues key="h" issues={hardware.issues} />],
                [t.ui.infra.node.system.nic, node && !m.lacks.measures.includes("nicDrops") ? <NodeNics key="n" nic={node.nic} /> : none],
                [s.page.rows.uptime, node?.uptime ? spanText(node.uptime, t.ui.about.duration) : none],
                [s.page.rows.last, ago(m.lastSeenAt, now, t.ui.time.ago) || none],
                [s.collect.title, <Collected key="c" machine={m} />],
                [s.program.title, <Program key="p" machine={m} memory={node?.agentMemoryBytes} carried={carried} />],
                [s.page.rows.added, shortDate(m.createdAt, now)],
                ...(wide ? [[s.page.silencesTitle, s.page.silencesEmpty] as const] : []),
                [s.page.rows.sometimesOff, m.sometimesOff ? s.page.yes : s.page.no],
              ] as [string, ReactNode][]).filter(([, value]) => value !== none)}
            />
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}

/** 收着什么，旁边就能改 */
function Collected({ machine: m }: { machine: MachineDetail["machine"] }) {
  const { t } = useI18n();
  const canManage = useCan()("clusters.manage");
  return (
    <span className="two">
      <span>{collectText(m, t)}</span>
      {canManage && <span><ChangeCollect machine={m} /></span>}
    </span>
  );
}

/** 上面的 Agent 是哪一版、要不要更新、自己用着多少内存；管得了的人点得了 */
function Program({ machine: m, memory, carried }: { machine: MachineDetail["machine"]; memory?: number; carried: string }) {
  const { t } = useI18n();
  const canManage = useCan()("clusters.manage");
  const text = programText(m, carried, useNow(), t);
  const { button, dialog } = useUpdateProgram(carried);
  return (
    <span className="two">
      <span className="mono">{text.version}</span>
      {text.line && <small className={text.tone === "warn" ? "t-warn" : undefined}>{text.line}</small>}
      {memory !== undefined && <small>{fill(t.ui.machines.program.memory, { size: formatBytes(memory, 0) })}</small>}
      {canManage && m.program.canUpdate && <span>{button(m)}</span>}
      {dialog}
    </span>
  );
}

function HardwareIssues({ issues }: { issues: MachineDetail["hardware"]["issues"] }) {
  const { t } = useI18n();
  const s = t.ui.infra.hardware;
  return (
    <span className="two t-warn">
      {issues.map((x, i) => (
        <span key={i}>{hardwarePart(x, s) + t.ui.join.colon + hardwareSymptom(x, s)}</span>
      ))}
    </span>
  );
}
