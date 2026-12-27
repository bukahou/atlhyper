"use client";

/**
 * 详情抽屉里的操作按钮：Deployment 调副本数 / 重启 / 换镜像，StatefulSet、DaemonSet 重启，Pod 重启 / 看容器日志。
 * 没有权限的显示锁住的按钮（cluster.operate；日志要 pod.logs.read）。其余类型没有操作，不显示这一行。
 * AtlHyper 自己的工作负载：镜像与副本数不给改，写明原因与去哪改（后端随详情给 ownWorkload，下发时也会拒绝）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { Permission } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import type { NamespacedTarget } from "@/queries/keys";
import { resourceDetailQuery } from "@/queries/resource-detail";
import { Btn, LockedBtn } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { ImageModal, RestartDeploymentModal, RestartWorkloadModal, ScaleModal } from "./DeploymentOps";
import { PodLogsModal, RestartPodModal } from "./PodOps";

type ActionKey = "scale" | "restart" | "image" | "restartPod" | "logs";

const isRestartableWorkload = (kind: string): kind is "statefulset" | "daemonset" => kind === "statefulset" || kind === "daemonset";

/** AtlHyper 自己的工作负载不给做的 */
const CHANGES_PROGRAM: ActionKey[] = ["scale", "image"];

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
  const { clusterId } = useCurrentCluster();
  const own = useQuery({ ...resourceDetailQuery(clusterId, "deployment", target), enabled: clusterId !== "" && kind === "deployment" }).data?.item.ownWorkload === true;
  const actions = ACTIONS[kind] ?? [];
  if (actions.length === 0) return null;
  const close = () => setOpen(null);
  const props = { target, onSubmitted, onClose: close };
  return (
    <div className="row wrap">
      {actions.map((a) =>
        own && CHANGES_PROGRAM.includes(a.key) ? (
          <LockedBtn key={a.key} title={t.ui.credentials.own.workload}>
            {o.actions[a.key]}
          </LockedBtn>
        ) : can(a.need) ? (
          <Btn key={a.key} small onClick={() => setOpen(a.key)}>
            {o.actions[a.key]}
          </Btn>
        ) : (
          <LockedAction key={a.key} need={a.need}>
            {o.actions[a.key]}
          </LockedAction>
        ),
      )}
      {own && <p className="sm mut2">{t.ui.credentials.own.workload}</p>}
      {open === "scale" && <ScaleModal {...props} />}
      {open === "restart" && (isRestartableWorkload(kind) ? <RestartWorkloadModal kind={kind} {...props} /> : <RestartDeploymentModal {...props} />)}
      {open === "image" && <ImageModal {...props} />}
      {open === "restartPod" && <RestartPodModal {...props} />}
      {open === "logs" && <PodLogsModal target={target} onClose={close} />}
    </div>
  );
}
