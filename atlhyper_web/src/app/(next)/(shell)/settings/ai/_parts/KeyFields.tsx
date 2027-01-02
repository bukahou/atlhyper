"use client";

/** 填一把密钥的几项：厂商、密钥、接口地址（加密钥、改密钥、接入模型时填新的都用它） */
import type { AIKey, ProviderModelInfo } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { baseUrlRequiredOf, keyRequirementOf, vendorName, vendorOptions, type KeyDraft } from "@/lib/ai/ai-key-form";
import { fill } from "@/lib/format/template";
import { Field } from "@/ui/primitives/layout";

export function KeyFields({ draft, editing, models, onChange }: { draft: KeyDraft; editing: AIKey | null; models: ProviderModelInfo[]; onChange: (draft: KeyDraft) => void }) {
  const { t } = useI18n();
  const k = t.ui.credentials.keys;
  const requirement = keyRequirementOf(models, draft.provider);
  const optional = requirement === "clusterIdentity" ? k.keyKeyless : requirement === "selfHosted" ? k.keySelfHosted : undefined;
  const hint = editing?.state === "set" ? fill(k.keyKeep, { masked: editing.masked }) : editing?.state === "unreadable" || editing?.state === "needed" ? k.state[editing.state] : optional;
  return (
    <>
      <Field label={k.vendor}>
        <select
          className="input"
          value={draft.provider}
          onChange={(e) => {
            const picked = models.find((v) => v.provider === e.target.value);
            if (picked) onChange({ ...draft, provider: picked.provider });
          }}
        >
          {vendorOptions(models, editing?.provider ?? null).map((v) => <option key={v.provider} value={v.provider}>{vendorName(models, v.provider, k)}</option>)}
        </select>
      </Field>
      <Field label={k.key} hint={hint}>
        <input className="input" type="password" autoComplete="off" value={draft.apiKey} placeholder={k.keyPlaceholder} onChange={(e) => onChange({ ...draft, apiKey: e.target.value })} />
      </Field>
      <Field label={k.baseUrl} hint={baseUrlRequiredOf(models, draft.provider) ? k.baseUrlNeeded : k.baseUrlHint}>
        <input className="input mono" value={draft.baseUrl} placeholder="https://" onChange={(e) => onChange({ ...draft, baseUrl: e.target.value })} />
      </Field>
    </>
  );
}
