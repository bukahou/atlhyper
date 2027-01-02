"use client";

/** 加一把密钥 / 改密钥。改的时候用着它的模型都跟着变；换了去处没重新填密钥时，后端拒绝，原因写在表单里 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIKey, AIProviderKind, ProviderModelInfo } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { addressMissing, keyCreateBody, keyDraftOf, keyFailureText, keyUpdateChanges, newKeyMissing } from "@/lib/ai/ai-key-form";
import { saveAIKeyMutation } from "@/queries/ai-settings";
import { fill } from "@/lib/format/template";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { KeyFields } from "./KeyFields";

export function KeyModal({ editing, models, defaultProvider, onClose }: { editing: AIKey | null; models: ProviderModelInfo[]; defaultProvider: AIProviderKind; onClose: () => void }) {
  const { t } = useI18n();
  const k = t.ui.credentials.keys;
  const [draft, setDraft] = useState(() => keyDraftOf(editing, defaultProvider));
  const [touched, setTouched] = useState(false);
  const save = useMutation(saveAIKeyMutation());
  const missing = editing === null && newKeyMissing(draft, models) ? "required" : addressMissing(draft, models) ? "address_required" : null;
  const submit = () => {
    setTouched(true);
    if (missing) return;
    save.mutate(editing ? { id: editing.id, body: keyUpdateChanges(draft) } : { body: keyCreateBody(draft) }, {
      onSuccess: () => {
        toast(k.savedToast);
        onClose();
      },
    });
  };
  const failure = touched && missing ? k.problems[missing] : save.isError ? keyFailureText(save.error, k, t.ui.join.list) || k.failed : "";
  const users = editing?.usedBy.map((u) => u.name).join(t.ui.join.list) ?? "";
  return (
    <Modal title={editing ? k.editTitle : k.add} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} />}>
      <KeyFields draft={draft} editing={editing} models={models} onChange={setDraft} />
      <Field label={k.name}>
        <input className="input" value={draft.name} placeholder={k.namePlaceholder} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
      </Field>
      {failure && <Note tone="crit">{failure}</Note>}
      {users && <p className="sm mut">{fill(editing && draft.provider !== editing.provider ? k.vendorChanged : k.affects, { models: users })}</p>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
