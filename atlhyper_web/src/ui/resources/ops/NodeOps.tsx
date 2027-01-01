"use client";

/**
 * 节点的封锁 / 解除封锁：按节点现在能不能接新 Pod（后端给的 schedulable）决定是哪一个。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCommandSettle } from "@/hooks/useCommandSettle";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { nodeSchedulingMutation } from "@/queries/cluster-mutations";
import { clusterKeys } from "@/queries/keys";
import { changeKeys, infraKeys } from "@/queries/keys-ui";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { OpsModal, useOpsPreview } from "./OpsModal";

export function NodeScheduleAction({ node, schedulable }: { node: string; schedulable: boolean }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const can = useCan();
  const [open, setOpen] = useState(false);
  // 等待放在按钮这一层（节点页一直在），弹窗关了也照样等
  const settle = useCommandSettle();
  const key = schedulable ? "cordon" : "uncordon";
  if (!can("cluster.operate")) return <LockedAction need="cluster.operate">{o.actions[key]}</LockedAction>;
  return (
    <>
      <Btn small icon="lock" onClick={() => setOpen(true)}>
        {o.actions[key]}
      </Btn>
      {open && (
        <ScheduleModal
          node={node}
          schedulable={schedulable}
          onSubmitted={(id) => void settle(id, [infraKeys.all, changeKeys.all, ...clusterKeys.resourceScope("node")])}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}

function ScheduleModal({ node, schedulable, onSubmitted, onClose }: { node: string; schedulable: boolean; onSubmitted: (commandId: string) => void; onClose: () => void }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const key = schedulable ? "cordon" : "uncordon";
  const preview = useOpsPreview({ kind: "node", action: key, namespace: "", name: node });
  const m = useMutation(nodeSchedulingMutation(clusterId));
  return (
    <OpsModal
      title={`${o.actions[key]} · ${node}`}
      preview={preview}
      what={o.what[key]}
      confirm={o.confirm[key]}
      submit={() => m.mutateAsync({ nodeName: node, currentlySchedulable: schedulable })}
      done={() => fill(o.done[key], { name: node })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    />
  );
}
