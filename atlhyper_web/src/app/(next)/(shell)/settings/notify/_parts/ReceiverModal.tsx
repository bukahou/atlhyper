"use client";

/** 新建 / 编辑接收人。Webhook 地址只写不读：编辑时留空 = 保持已存的不变（凭据装进一次性的盒子再交给请求） */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { saveNotifyReceiverMutation } from "@/queries/notify-routing";
import { receiverFormFrom, receiverFormProblems, receiverSettingsFromForm } from "@/lib/notify/notify-receiver-form";
import { sealCredential } from "@/lib/notify/notify-receiver-input";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import { emailValidator } from "@/lib/notify/email";
import type { NotifyReceiver } from "@/types/notify";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { ListInput } from "@/ui/primitives/ListInput";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function ReceiverModal({ editing, onClose }: { editing: NotifyReceiver | null; onClose: () => void }) {
  const { t } = useI18n();
  const n = t.notifications.receivers;
  const [draft, setDraft] = useState(() => receiverFormFrom(editing));
  const [touched, setTouched] = useState(false);
  const save = useMutation(saveNotifyReceiverMutation());
  const problems = receiverFormProblems(draft, editing);
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    save.mutate(
      { receiverId: editing?.id, settings: receiverSettingsFromForm(draft), takeCredential: sealCredential(draft.webhookUrl.trim()) },
      {
        onSuccess: () => {
          toast(editing ? n.updatedToast : n.createdToast);
          onClose();
        },
        onError: (e) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, t.notifications.errors, t.ui.join.paren)}`),
      },
    );
  };
  const keepHint = editing?.slack?.webhookConfigured ? n.credentialKeepHint : n.webhookUrlHint;
  return (
    <Modal title={editing ? n.editTitle : n.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} />}>
      <Field label={n.name}>
        <input className="input" value={draft.name} placeholder={n.namePlaceholder} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
      </Field>
      <Field label={n.type}>
        <Seg label={n.type} value={draft.type} onChange={(type) => setDraft({ ...draft, type })} options={[{ value: "slack", label: n.typeSlack }, { value: "email", label: n.typeEmail }]} />
      </Field>
      {draft.type === "slack" ? (
        <Field label={n.webhookUrl} hint={keepHint}>
          <input className="input" type="password" autoComplete="off" value={draft.webhookUrl} placeholder="https://hooks.slack.com/services/…" onChange={(e) => setDraft({ ...draft, webhookUrl: e.target.value })} />
        </Field>
      ) : (
        <>
          <ListInput label={n.recipients} values={draft.recipients} onChange={(recipients) => setDraft({ ...draft, recipients })} placeholder={n.recipientsPlaceholder} validate={emailValidator} invalidText={n.tagInputInvalidFormat} duplicateText={n.tagInputDuplicate} />
          <p className="sm mut">{n.emailSenderHint}</p>
        </>
      )}
      <Field label={t.ui.notify.afterSave}>
        <Seg label={t.ui.notify.afterSave} value={draft.enabled ? "on" : "off"} onChange={(v) => setDraft({ ...draft, enabled: v === "on" })} options={[{ value: "on", label: t.ui.notify.enableNow }, { value: "off", label: t.ui.notify.enableLater }]} />
      </Field>
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => n.problems[p]).join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
