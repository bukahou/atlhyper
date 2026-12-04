"use client";

/**
 * 详情抽屉里的操作按钮：Deployment 调副本数 / 重启 / 换镜像，StatefulSet、DaemonSet 重启，Pod 重启 / 看容器日志。
 * 没有权限的显示锁住的按钮（cluster.operate；日志要 pod.logs.read）。其余类型没有操作，不显示这一行。
 */
import { useState } from "react";
import type { Permission } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import type { NamespacedTarget } from "@/queries/keys";
import { Btn } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { ImageModal, RestartDeploymentModal, RestartWorkloadModal, ScaleModal } from "./DeploymentOps";
import { PodLogsModal, RestartPodModal } from "./PodOps";

type ActionKey = "scale" | "restart" | "image" | "restartPod" | "logs";

const isRestartableWorkload = (kind: string): kind is "statefulset" | "daemonset" => kind === "statefulset" || kind === "daemonset";

const ACTIONS: Record<string, { key: ActionKey; need: Permission }[]> = {
  deployment: [
    { key: "scale", need: "cluster.operate" },
    { key: "restart", need: "cluster.operate" },
    { key: "image", need: "cluster.operate" },
  ],
  statefulset: [{ key: "restart", need: "cluster.operate" }],
  daemonset: [{ key: "restart", need: "cluster.operate" }],
  pod: [
    { key: "restartPod", need: "cluster.operate" },
    { key: "logs", need: "pod.logs.read" },
  ],
};

export function ResourceActions({ kind, target, onSubmitted }: { kind: string; target: NamespacedTarget; onSubmitted: (commandId: string) => void }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const can = useCan();
  const [open, setOpen] = useState<ActionKey | null>(null);
  const actions = ACTIONS[kind] ?? [];
  if (actions.length === 0) return null;
  const close = () => setOpen(null);
  const props = { target, onSubmitted, onClose: close };
  return (
    <div className="row wrap">
      {actions.map((a) =>
        can(a.need) ? (
          <Btn key={a.key} small onClick={() => setOpen(a.key)}>
            {o.actions[a.key]}
          </Btn>
        ) : (
          <LockedAction key={a.key} need={a.need}>
            {o.actions[a.key]}
          </LockedAction>
        ),
      )}
      {open === "scale" && <ScaleModal {...props} />}
      {open === "restart" && (isRestartableWorkload(kind) ? <RestartWorkloadModal kind={kind} {...props} /> : <RestartDeploymentModal {...props} />)}
      {open === "image" && <ImageModal {...props} />}
      {open === "restartPod" && <RestartPodModal {...props} />}
      {open === "logs" && <PodLogsModal target={target} onClose={close} />}
    </div>
  );
}
