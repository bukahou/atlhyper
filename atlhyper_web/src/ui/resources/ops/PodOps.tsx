"use client";

/**
 * Pod 的两个弹窗：重启（删除后由控制器重建）与看容器日志（读操作，经指令通道现场读取，会记进审计）。
 * 日志不指定容器时由后端取默认容器。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { podLogsQuery } from "@/queries/cluster-content";
import { restartPodMutation } from "@/queries/cluster-mutations";
import type { NamespacedTarget } from "@/queries/keys";
import { fill } from "@/ui/format/template";
import { Modal } from "@/ui/overlays/Modal";
import { Chip } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { OpsModal, useOpsPreview } from "./OpsModal";
import { opsFailure } from "./ops-text";

type Props = { target: NamespacedTarget; onSubmitted: (commandId: string) => void; onClose: () => void };

export function RestartPodModal({ target, onSubmitted, onClose }: Props) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const preview = useOpsPreview({ kind: "pod", action: "restart", ...target });
  const m = useMutation(restartPodMutation(clusterId));
  return (
    <OpsModal
      title={`${o.actions.restartPod} · ${target.name}`}
      preview={preview}
      what={o.what.restartPod}
      confirm={o.confirm.restartPod}
      danger={(preview.data?.warnings.length ?? 0) > 0}
      submit={() => m.mutateAsync(target)}
      done={() => fill(o.done.restartPod, { name: target.name })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    />
  );
}

const TAILS = [200, 1000] as const;

export function PodLogsModal({ target, onClose }: { target: NamespacedTarget; onClose: () => void }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const [tail, setTail] = useState<(typeof TAILS)[number]>(200);
  const logs = useQuery(podLogsQuery(clusterId, { namespace: target.namespace, podName: target.name, containerName: "", tailLines: tail }));
  return (
    <Modal
      wide
      title={fill(o.logs.title, { pod: target.name })}
      onClose={onClose}
      footer={
        <button type="button" className="btn" onClick={onClose}>
          {t.ui.common.close}
        </button>
      }
    >
      <div className="row wrap">
        {TAILS.map((n) => (
          <Chip key={n} on={tail === n} onClick={() => setTail(n)}>
            {fill(o.logs.tail, { n })}
          </Chip>
        ))}
      </div>
      {logs.isPending ? (
        <p className="sm mut2">{o.logs.loading}</p>
      ) : logs.isError ? (
        <Note tone="crit">{fill(o.logs.failed, { reason: o.failed[opsFailure(logs.error)] })}</Note>
      ) : (
        <div className="codeblk tall">{logs.data || o.logs.empty}</div>
      )}
      <Note>{o.logs.note}</Note>
    </Modal>
  );
}
