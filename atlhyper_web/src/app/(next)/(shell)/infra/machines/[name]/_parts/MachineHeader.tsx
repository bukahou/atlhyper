"use client";

/** 标题：名字、现在怎样、不在集群里、大小；右边看它的日志、问 AtlHyper，管得了的人有「⋯」。没有封锁这一类节点才有的操作 */
import type { Machine } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { AskButton } from "@/ui/ask/AskButton";
import { fill } from "@/lib/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { useMachineMenu } from "@/ui/machines/MachineMenu";
import { machineState } from "@/ui/machines/state-text";
import { paths } from "@/lib/paths";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { PageHeader } from "@/ui/primitives/layout";

export function MachineHeader({ machine: m, clusterId, onRemoved }: { machine: Machine; clusterId: string; onRemoved: () => void }) {
  const { t } = useI18n();
  const canManage = useCan()("clusters.manage");
  const { menu, dialogs } = useMachineMenu(clusterId, onRemoved);
  const state = machineState(m, useNow(), t);
  const title = (
    <span className="row wrap">
      <span className="mono">{m.name}</span>
      <Pill tone={state.tone}>{state.text}</Pill>
      <Tag line>{t.ui.machines.page.tag}</Tag>
      {m.cpuCores > 0 && <Tag line>{fill(t.ui.infra.node.size, { cores: m.cpuCores, memory: formatBytes(m.memoryBytes, 0) })}</Tag>}
    </span>
  );
  return (
    <>
      {dialogs}
      <PageHeader
        className="c12"
        title={title}
        actions={
          <span className="row wrap">
            <Btn small href={paths.machineLogs(m.name)}>{t.ui.machines.logs.open}</Btn>
            <AskButton>{t.ui.infra.node.ask}</AskButton>
            {canManage && menu(m)}
          </span>
        }
      />
    </>
  );
}
