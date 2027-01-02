"use client";

/** 接入 / 编辑模型：选用哪把密钥（或当场填一把新的），再选哪个模型 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIProvider, ProviderListResponse } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { createAIProviderMutation, updateAIProviderMutation, type KeyChoice } from "@/queries/ai-settings";
import { keyCreateBody, keyFailureText, keyLabel } from "@/lib/ai/ai-key-form";
import { initialProviderForm, keyOptions, modelFields, presetModelsOf, providerFormProblems, vendorOfDraft, withCustomModelToggled, withKeyChanged } from "@/lib/ai/ai-provider-form";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { KeyFields } from "./KeyFields";

/** 下拉里「填一把新的」那一项的值 */
const NEW_KEY = "new";

export function ProviderModal({ editing, list, onClose }: { editing: AIProvider | null; list: ProviderListResponse; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.ai.providerModal;
  const k = t.ui.credentials.keys;
  const { keys, models } = list;
  const [draft, setDraft] = useState(() => initialProviderForm(editing, keys, models, list.defaultProvider));
  const [touched, setTouched] = useState(false);
  const create = useMutation(createAIProviderMutation());
  const update = useMutation(updateAIProviderMutation());
  const problems = providerFormProblems(draft, models);
  const presets = presetModelsOf(models, vendorOfDraft(draft, keys));
  const options = keyOptions(keys, models, editing);
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    const done = (text: string) => () => {
      toast(text);
      onClose();
    };
    const key: KeyChoice = draft.keyId === null ? { newKey: keyCreateBody(draft.newKey) } : { keyId: draft.keyId };
    if (editing) update.mutate({ providerId: editing.id, key, changes: modelFields(draft) }, { onSuccess: done(m.updatedToast) });
    else create.mutate({ key, model: modelFields(draft) }, { onSuccess: done(m.createdToast) });
  };
  const failed = create.error ?? update.error;
  const failure = touched && problems.length > 0 ? problems.map((p) => m.problems[p]).join(t.ui.join.clause) : failed ? keyFailureText(failed, k, t.ui.join.list) || t.aiSettingsPage.saveFailed : "";
  return (
    <Modal title={editing ? m.editTitle : m.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={create.isPending || update.isPending} />}>
      {options.length > 0 && (
        <Field label={k.which}>
          <select className="input" value={draft.keyId ?? NEW_KEY} onChange={(e) => setDraft(withKeyChanged(draft, { keyId: e.target.value === NEW_KEY ? null : Number(e.target.value) }, keys, models))}>
            {options.map((key) => <option key={key.id} value={key.id}>{keyLabel(key, models, { ...k, state: { set: "", ...k.state } })}</option>)}
            <option value={NEW_KEY}>{k.newOne}</option>
          </select>
        </Field>
      )}
      {draft.keyId === null && <KeyFields draft={draft.newKey} editing={null} models={models} onChange={(newKey) => setDraft(withKeyChanged(draft, { newKey }, keys, models))} />}
      <Field label={m.name}>
        <input className="input" value={draft.name} placeholder={m.namePlaceholder} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
      </Field>
      <Field label={m.model}>
        {presets.length > 0 && (
          <Seg
            label={m.model}
            value={draft.useCustomModel ? "custom" : "preset"}
            onChange={(v) => setDraft(withCustomModelToggled(draft, v === "custom", keys, models))}
            options={[{ value: "preset", label: m.model }, { value: "custom", label: m.customModel }]}
          />
        )}
        {draft.useCustomModel || presets.length === 0 ? (
          <input className="input mono" value={draft.customModel} placeholder={m.customModelPlaceholder} onChange={(e) => setDraft({ ...draft, customModel: e.target.value, useCustomModel: true })} />
        ) : (
          <select className="input mono" value={draft.model} onChange={(e) => setDraft({ ...draft, model: e.target.value })}>
            {presets.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        )}
      </Field>
      <Field label={m.description}>
        <input className="input" value={draft.description} placeholder={m.descriptionPlaceholder} onChange={(e) => setDraft({ ...draft, description: e.target.value })} />
      </Field>
      {failure && <Note tone="crit">{failure}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
