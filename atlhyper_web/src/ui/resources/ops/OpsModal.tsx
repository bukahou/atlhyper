"use client";

/**
 * 写操作弹窗的骨架：现在的状态（预览接口给的事实与提醒）、这次要填的、会发生什么、会记进审计。
 * 下发成功后提示、关掉弹窗，把指令编号交给调用方去等终态再刷新（等待要放在不随弹窗卸载的地方）。
 */
import { useState, type ReactNode } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { AxiosResponse } from "axios";
import type { CommandResponse } from "@/api/commands";
import type { OpsPreview, OpsPreviewTarget } from "@/api/ops-preview";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { toast } from "@/lib/toast";
import { opsPreviewQuery } from "@/queries/ops-preview";
import { fill } from "@/lib/format/template";
import { argoLead } from "@/ui/plans/argo-text";
import { PlanImpact } from "@/ui/plans/PlanImpact";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Note } from "@/ui/primitives/layout";
import { opsFailure, previewPhraseText, type OpsFailure } from "./ops-text";

export function useOpsPreview(target: OpsPreviewTarget) {
  const { clusterId } = useCurrentCluster();
  return useQuery(opsPreviewQuery(clusterId, target));
}

function PreviewFacts({ query }: { query: UseQueryResult<OpsPreview> }) {
  const { t } = useI18n();
  const o = t.ui.ops;
  const kinds = t.ui.resources.kinds;
  if (query.isPending) return <p className="sm mut2">{o.previewLoading}</p>;
  if (!query.data) return <p className="sm mut2">{o.previewFailed}</p>;
  const facts = query.data.facts.map((p) => previewPhraseText(p, o.facts, kinds)).filter((x): x is string => x !== null);
  const warnings = query.data.warnings.map((p) => previewPhraseText(p, o.warnings, kinds)).filter((x): x is string => x !== null);
  const argo = query.data.argo;
  const argoText = argo ? argoLead(argo, o.argo) : "";
  return (
    <>
      {facts.length > 0 && <p className="sm">{facts.join(t.ui.join.clause)}</p>}
      {warnings.map((w) => (
        <Note key={w} tone="warn">
          {w}
        </Note>
      ))}
      {query.data.impact && <PlanImpact impact={query.data.impact} />}
      {argo && argoText && (
        <Note tone={argo.blocked || !argo.policyKnown ? "warn" : ""} icon={argo.blocked || !argo.policyKnown ? undefined : "info"}>
          {argoText}
          {argo.gitEdits.length > 0 && (argo.blocked || argo.reverted) && (
            <>
              <br />
              {argo.path ? fill(o.argo.whereRepo, { repo: argo.repoUrl, path: argo.path }) : o.argo.where}
              {argo.gitEdits.map((e) => (
                <span key={e.field} className="mono xs">
                  <br />
                  {e.field}: {e.value}
                </span>
              ))}
            </>
          )}
        </Note>
      )}
    </>
  );
}

export function OpsModal({
  title,
  preview,
  what,
  confirm,
  danger,
  disabled,
  submit,
  done,
  onSubmitted,
  onClose,
  children,
}: {
  title: string;
  preview: UseQueryResult<OpsPreview>;
  what: string;
  confirm: string;
  danger?: boolean;
  disabled?: boolean;
  submit: () => Promise<AxiosResponse<CommandResponse>>;
  /** 下发成功的提示（调用方按填的值拼好） */
  done: () => string;
  onSubmitted: (commandId: string) => void;
  onClose: () => void;
  children?: ReactNode;
}) {
  const { t } = useI18n();
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<OpsFailure | null>(null);
  const run = async () => {
    setPending(true);
    setFailure(null);
    try {
      const res = await submit();
      toast.success(done());
      onClose();
      onSubmitted(res.data.commandId);
    } catch (e) {
      console.error("写操作没有下发成功", e);
      setFailure(opsFailure(e));
    } finally {
      setPending(false);
    }
  };
  return (
    <Modal title={title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={() => void run()} confirm={confirm} danger={danger} pending={pending} disabled={disabled} />}>
      <PreviewFacts query={preview} />
      {children}
      <p className="sm mut">{what}</p>
      {failure && <Note tone="crit">{t.ui.ops.failed[failure]}</Note>}
      <Note>{t.ui.common.auditNote}</Note>
    </Modal>
  );
}
