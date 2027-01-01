"use client";

/**
 * Deployment 的三个写操作弹窗：调副本数、滚动重启、换镜像；StatefulSet / DaemonSet 的滚动重启。
 */
import { useState } from "react";
import { useDebouncedValue } from "@/hooks/useDebouncedValue";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import type { RestartableWorkload } from "@/api/workload";
import { restartDeploymentMutation, restartWorkloadMutation, scaleDeploymentMutation, updateDeploymentImageMutation } from "@/queries/cluster-mutations";
import type { NamespacedTarget } from "@/queries/keys";
import { fill } from "@/lib/format/template";
import { Field } from "@/ui/primitives/layout";
import { OpsModal, useOpsPreview } from "./OpsModal";

type Props = { target: NamespacedTarget; onSubmitted: (commandId: string) => void; onClose: () => void };

/** 0 或正整数（只做输入格式校验，上限由后端校验） */
const parseReplicas = (raw: string): number | null => (/^\d+$/.test(raw.trim()) ? Number(raw.trim()) : null);

export function ScaleModal({ target, onSubmitted, onClose }: Props) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const [raw, setRaw] = useState("");
  const replicas = parseReplicas(raw);
  // 填的数停下来再交给预览：后端按它算节点还剩多少、放不放得下
  const typed = useDebouncedValue(replicas);
  const preview = useOpsPreview({ kind: "deployment", action: "scale", ...target, ...(typed !== null ? { replicas: typed } : {}) });
  const m = useMutation(scaleDeploymentMutation(clusterId));
  return (
    <OpsModal
      title={`${o.actions.scale} · ${target.name}`}
      preview={preview}
      what={o.what.scale}
      confirm={o.confirm.scale}
      disabled={replicas === null}
      submit={() => m.mutateAsync({ ...target, replicas: replicas ?? 0 })}
      done={() => fill(o.done.scale, { name: target.name, n: replicas ?? 0 })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    >
      <Field label={o.fields.replicas} hint={o.fields.replicasHint}>
        <input className="input" type="number" min={0} step={1} inputMode="numeric" value={raw} onChange={(e) => setRaw(e.target.value)} aria-label={o.fields.replicas} />
      </Field>
    </OpsModal>
  );
}

export function RestartDeploymentModal({ target, onSubmitted, onClose }: Props) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const preview = useOpsPreview({ kind: "deployment", action: "restart", ...target });
  const m = useMutation(restartDeploymentMutation(clusterId));
  return (
    <OpsModal
      title={`${o.actions.restart} · ${target.name}`}
      preview={preview}
      what={o.what.restart}
      confirm={o.confirm.restart}
      submit={() => m.mutateAsync(target)}
      done={() => fill(o.done.restart, { name: target.name })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    />
  );
}

const RESTART_WHAT = { statefulset: "restartStatefulSet", daemonset: "restartDaemonSet" } as const;

/** StatefulSet / DaemonSet 的滚动重启：与 Deployment 同一个重启指令，权限与审计相同 */
export function RestartWorkloadModal({ kind, target, onSubmitted, onClose }: Props & { kind: RestartableWorkload }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const preview = useOpsPreview({ kind, action: "restart", ...target });
  const m = useMutation(restartWorkloadMutation(clusterId, kind));
  return (
    <OpsModal
      title={`${o.actions.restart} · ${target.name}`}
      preview={preview}
      what={o.what[RESTART_WHAT[kind]]}
      confirm={o.confirm.restart}
      submit={() => m.mutateAsync(target)}
      done={() => fill(o.done.restart, { name: target.name })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    />
  );
}

export function ImageModal({ target, onSubmitted, onClose }: Props) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const { clusterId } = useCurrentCluster();
  const preview = useOpsPreview({ kind: "deployment", action: "image", ...target });
  const m = useMutation(updateDeploymentImageMutation(clusterId));
  const containers = preview.data?.containers ?? [];
  const [picked, setPicked] = useState("");
  const [image, setImage] = useState("");
  const container = containers.find((c) => c.name === picked) ?? containers[0];
  const next = image.trim();
  const locked = container?.sidecar ?? false; // sidecar 写在初始化容器里，还不能在这里改
  return (
    <OpsModal
      title={`${o.actions.image} · ${target.name}`}
      preview={preview}
      what={o.what.image}
      confirm={o.confirm.image}
      disabled={!container || locked || next === "" || next === container.image}
      submit={() => m.mutateAsync({ ...target, containerName: container?.name ?? "", oldImage: container?.image ?? "", newImage: next })}
      done={() => fill(o.done.image, { container: container?.name ?? "", image: next })}
      onSubmitted={onSubmitted}
      onClose={onClose}
    >
      {containers.length > 1 && (
        <Field label={o.fields.container}>
          <select className="input" value={container?.name ?? ""} onChange={(e) => setPicked(e.target.value)} aria-label={o.fields.container}>
            {containers.map((c) => (
              <option key={c.name} value={c.name}>
                {c.sidecar ? fill(t.ui.resources.detail.sidecarName, { name: c.name }) : c.name}
              </option>
            ))}
          </select>
        </Field>
      )}
      <Field label={o.fields.image} hint={container ? fill(locked ? o.fields.sidecarLocked : o.fields.imageNow, { image: container.image, container: container.name }) : undefined}>
        <input className="input mono" type="text" disabled={locked} value={image} onChange={(e) => setImage(e.target.value)} placeholder={container?.image ?? ""} aria-label={o.fields.image} autoComplete="off" spellCheck={false} />
      </Field>
    </OpsModal>
  );
}
