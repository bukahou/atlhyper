"use client";

/**
 * 登记集群（ID、显示名、描述 → 登记 → 紧接着签发接入令牌并只显示一次），或改显示名与描述。
 * 登记成功、签发失败时如实说「登记好了、令牌没签发」，让人在卡片上补签。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ClusterRegistryItem } from "@/api/cluster-registry";
import { useI18n } from "@/i18n/context";
import { issueClusterTokenMutation, registerClusterMutation, updateClusterProfileMutation } from "@/queries/cluster-registry";
import {
  CLUSTER_DESCRIPTION_MAX_CHARS,
  CLUSTER_ID_MAX_LENGTH,
  CLUSTER_NAME_MAX_CHARS,
  clusterIdProblem,
  clusterProfileProblem,
  clusterWriteFailure,
} from "@/lib/cluster-registry-input";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

const ID_PROBLEM = { length: "idLength", charset: "idCharset" } as const;

export function ClusterModal({ mode, cluster, onClose, onToken }: { mode: "register" | "edit"; cluster: ClusterRegistryItem | null; onClose: () => void; onToken: (clusterId: string, token: string) => void }) {
  const { t } = useI18n();
  const r = t.clusterRegistry;
  const [clusterId, setClusterId] = useState(cluster?.clusterId ?? "");
  const [name, setName] = useState(cluster?.name || cluster?.clusterId || "");
  const [description, setDescription] = useState(cluster?.description ?? "");
  const [touched, setTouched] = useState(false);
  const [pending, setPending] = useState(false);
  const register = useMutation(registerClusterMutation());
  const issue = useMutation(issueClusterTokenMutation());
  const update = useMutation(updateClusterProfileMutation());
  const idProblem = mode === "register" ? clusterIdProblem(clusterId) : null;
  const profileProblem = clusterProfileProblem(name, description);
  const problems = [idProblem && r.errors[ID_PROBLEM[idProblem]], profileProblem && r.errors[profileProblem]].filter(Boolean);
  const failText = (e: unknown) => `${t.ui.common.failedPrefix}${r.errors[clusterWriteFailure(e)]}`;

  const submit = async () => {
    setTouched(true);
    if (problems.length > 0) return;
    if (mode === "edit" && cluster) {
      update.mutate({ clusterId: cluster.clusterId, name: name.trim(), description: description.trim() }, { onSuccess: () => { toast(r.updatedToast); onClose(); }, onError: (e) => toast(failText(e)) });
      return;
    }
    setPending(true);
    try {
      await register.mutateAsync({ clusterId, name: name.trim(), description: description.trim() });
    } catch (e) {
      toast(failText(e));
      setPending(false);
      return;
    }
    try {
      await issue.mutateAsync({ clusterId, deliverToken: (token) => onToken(clusterId, token) });
    } catch {
      toast(t.ui.clusters.registeredNoToken);
      onClose();
    } finally {
      setPending(false);
    }
  };
  return (
    <Modal
      title={mode === "register" ? r.registerTitle : r.editTitle}
      onClose={onClose}
      footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={mode === "register" ? r.register : t.ui.common.save} pending={pending || update.isPending} />}
    >
      <Field label={r.clusterId} hint={mode === "register" ? `${r.clusterIdFormatHint} ${r.clusterIdMatchHint}` : undefined}>
        <input className="input mono" value={clusterId} disabled={mode === "edit" || !!cluster} maxLength={CLUSTER_ID_MAX_LENGTH} onChange={(e) => setClusterId(e.target.value)} />
      </Field>
      <Field label={r.displayName} hint={r.displayNameHint}>
        <input className="input" value={name} maxLength={CLUSTER_NAME_MAX_CHARS} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={r.description} hint={r.descriptionHint}>
        <input className="input" value={description} maxLength={CLUSTER_DESCRIPTION_MAX_CHARS} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && problems.length > 0 && <Note tone="crit">{problems.join(t.ui.join.clause)}</Note>}
    </Modal>
  );
}
