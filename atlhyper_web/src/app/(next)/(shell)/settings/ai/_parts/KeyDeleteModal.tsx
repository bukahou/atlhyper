"use client";

/** 删一把密钥：还有模型在用时先说清楚是哪几个、怎么办，不给删；没有模型在用才确认删除 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIKey } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { keyFailureText } from "@/lib/ai/ai-key-form";
import { deleteAIKeyMutation } from "@/queries/ai-settings";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Modal } from "@/ui/overlays/Modal";

export function KeyDeleteModal({ target, onClose }: { target: AIKey; onClose: () => void }) {
  const { t } = useI18n();
  const k = t.ui.credentials.keys;
  const del = useMutation(deleteAIKeyMutation());
  if (target.usedBy.length > 0)
    return (
      <Modal title={k.inUseTitle} onClose={onClose} footer={<Btn onClick={onClose}>{k.understood}</Btn>}>
        <p className="sm">{fill(k.inUseBody, { models: target.usedBy.map((u) => u.name).join(t.ui.join.list) })}</p>
      </Modal>
    );
  return (
    <ConfirmModal
      danger
      title={k.deleteTitle}
      confirm={t.ui.common.delete}
      pending={del.isPending}
      onClose={onClose}
      onConfirm={() =>
        del.mutate(target.id, {
          onSuccess: () => {
            toast(k.deletedToast);
            onClose();
          },
          onError: (e) => toast(`${t.ui.common.failedPrefix}${keyFailureText(e, k, t.ui.join.list) || t.aiSettingsPage.deleteFailed}`),
        })
      }
    >
      <p className="sm mut">{k.deleteBody}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </ConfirmModal>
  );
}
