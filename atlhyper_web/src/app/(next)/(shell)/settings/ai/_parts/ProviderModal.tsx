"use client";

/** 接入 / 编辑模型。密钥只写不读：编辑时留空 = 不换 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIProvider, AIProviderKind, ProviderModelInfo } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { createAIProviderMutation, updateAIProviderMutation } from "@/queries/ai-settings";
import {
  initialProviderForm,
  keyRequirementOf,
  presetModelsOf,
  providerCreateBody,
  providerFormProblems,
  providerUpdateChanges,
  vendorOptions,
  withCustomModelToggled,
  withProviderVendor,
} from "@/lib/ai-provider-form";
import { fill } from "@/ui/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function ProviderModal({ editing, models, defaultProvider, onClose }: { editing: AIProvider | null; models: ProviderModelInfo[]; defaultProvider: AIProviderKind; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.ai.providerModal;
  const [draft, setDraft] = useState(() => initialProviderForm(editing, models, defaultProvider));
  const [touched, setTouched] = useState(false);
  const create = useMutation(createAIProviderMutation());
  const update = useMutation(updateAIProviderMutation());
  const problems = providerFormProblems(draft, editing, models);
  const presets = presetModelsOf(models, draft.provider);
  const fail = () => toast(`${t.ui.common.failedPrefix}${t.aiSettingsPage.saveFailed}`);
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    const done = (text: string) => () => {
      toast(text);
      onClose();
    };
    if (editing) update.mutate({ providerId: editing.id, changes: providerUpdateChanges(draft) }, { onSuccess: done(m.updatedToast), onError: fail });
    else create.mutate(providerCreateBody(draft), { onSuccess: done(m.createdToast), onError: fail });
  };
  const keyRequirement = keyRequirementOf(models, draft.provider);
  const keyHint = editing?.apiKeySet
    ? fill(m.keyKeep, { masked: editing.apiKeyMasked })
    : keyRequirement === "clusterIdentity"
      ? m.keyKeyless
      : keyRequirement === "selfHosted"
        ? m.keySelfHosted
        : undefined;
  return (
    <Modal title={editing ? m.editTitle : m.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={create.isPending || update.isPending} />}>
      <div className="pform">
        <Field label={m.vendor}>
          <select className="input" value={draft.provider} onChange={(e) => {
              const picked = models.find((v) => v.provider === e.target.value);
              if (picked) setDraft(withProviderVendor(draft, picked.provider, models));
            }}>
            {vendorOptions(models, editing).map((v) => <option key={v.provider} value={v.provider}>{v.name}</option>)}
          </select>
        </Field>
        <Field label={m.name}>
          <input className="input" value={draft.name} placeholder={m.namePlaceholder} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
        </Field>
      </div>
      <Field label={m.model}>
        {presets.length > 0 && (
          <Seg
            label={m.model}
            value={draft.useCustomModel ? "custom" : "preset"}
            onChange={(v) => setDraft(withCustomModelToggled(draft, v === "custom", models))}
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
      <Field label={m.key} hint={keyHint}>
        <input className="input" type="password" autoComplete="off" value={draft.apiKey} placeholder={m.keyPlaceholder} onChange={(e) => setDraft({ ...draft, apiKey: e.target.value })} />
      </Field>
      <Field label={m.baseUrl} hint={m.baseUrlHint}>
        <input className="input mono" value={draft.baseUrl} placeholder="https://" onChange={(e) => setDraft({ ...draft, baseUrl: e.target.value })} />
      </Field>
      <Field label={m.description}>
        <input className="input" value={draft.description} placeholder={m.descriptionPlaceholder} onChange={(e) => setDraft({ ...draft, description: e.target.value })} />
      </Field>
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => m.problems[p]).join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
