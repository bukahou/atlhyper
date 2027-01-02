import type { AIKey, AIProvider, AIProviderKind, ProviderCreateRequest, ProviderModelInfo, ProviderUpdateRequest } from "@/api/ai-provider";
import { addressMissing, keyDraftOf, newKeyMissing, type KeyDraft } from "./ai-key-form";

/** 接入 / 编辑模型的表单里正在编辑的值 */
export interface ProviderFormDraft {
  name: string;
  /** 用已有的哪一把密钥；null = 填一把新的（newKey） */
  keyId: number | null;
  newKey: KeyDraft;
  /** 从预设列表里选的模型 */
  model: string;
  /** 手填的模型名（预设列表里没有时用） */
  customModel: string;
  useCustomModel: boolean;
  description: string;
}

/** 某个厂商的预设模型列表 */
export function presetModelsOf(models: ProviderModelInfo[], provider: string): string[] {
  return models.find((entry) => entry.provider === provider)?.models ?? [];
}

/** 这个模型现在是哪家的：选中的那把密钥，或正在填的新密钥 */
export function vendorOfDraft(draft: ProviderFormDraft, keys: AIKey[]): AIProviderKind {
  return keys.find((key) => key.id === draft.keyId)?.provider ?? draft.newKey.provider;
}

/** 打开弹窗时的表单：编辑时按已有的模型填；新建时先选最近加的、还能用来接模型的那把密钥，一把都没有就填新的 */
export function initialProviderForm(editing: AIProvider | null, keys: AIKey[], models: ProviderModelInfo[], defaultProvider: AIProviderKind): ProviderFormDraft {
  const newKey = keyDraftOf(null, defaultProvider);
  if (editing === null) {
    const latest = keyOptions(keys, models, null).at(-1);
    return {
      name: "",
      keyId: latest?.id ?? null,
      newKey,
      model: presetModelsOf(models, latest?.provider ?? defaultProvider)[0] ?? "",
      customModel: "",
      useCustomModel: false,
      description: "",
    };
  }
  // 已存的模型不在预设列表里：当作手填的模型显示
  const isPresetModel = presetModelsOf(models, editing.provider).includes(editing.model);
  return {
    name: editing.name,
    keyId: editing.keyId,
    newKey,
    model: isPresetModel ? editing.model : "",
    customModel: isPresetModel ? "" : editing.model,
    useCustomModel: !isPresetModel,
    description: editing.description,
  };
}

/** 能选哪几把密钥：厂商新建时不可选的只列模型现在用着的那一把（规则在后端，这里照着 creatable 列） */
export function keyOptions(keys: AIKey[], models: ProviderModelInfo[], editing: AIProvider | null): AIKey[] {
  return keys.filter((key) => key.provider === editing?.provider || models.find((entry) => entry.provider === key.provider)?.creatable);
}

/** 换了密钥（或新密钥的厂商）之后：选中的预设模型不是这家的时，换成这家的第一个（这家没有预设时清空，等人填）；手填的不动 */
export function withKeyChanged(before: ProviderFormDraft, change: Partial<Pick<ProviderFormDraft, "keyId" | "newKey">>, keys: AIKey[], models: ProviderModelInfo[]): ProviderFormDraft {
  const draft = { ...before, ...change };
  const presets = presetModelsOf(models, vendorOfDraft(draft, keys));
  const keepsModel = draft.useCustomModel || presets.includes(draft.model);
  return keepsModel ? draft : { ...draft, model: presets[0] ?? "" };
}

/** 切换「手填模型」：关掉手填时回到当前厂商的第一个预设模型 */
export function withCustomModelToggled(draft: ProviderFormDraft, useCustomModel: boolean, keys: AIKey[], models: ProviderModelInfo[]): ProviderFormDraft {
  const presets = presetModelsOf(models, vendorOfDraft(draft, keys));
  return {
    ...draft,
    useCustomModel,
    model: !useCustomModel && presets.length > 0 ? presets[0] : draft.model,
  };
}

/** 表单里实际选中的模型名（手填优先） */
function modelOfForm(draft: ProviderFormDraft): string {
  return (draft.useCustomModel ? draft.customModel : draft.model).trim();
}

type ProviderFormProblem = "nameRequired" | "modelRequired" | "apiKeyRequired" | "baseUrlRequired";

/** 表单的问题；空数组 = 可以保存 */
export function providerFormProblems(draft: ProviderFormDraft, models: ProviderModelInfo[]): ProviderFormProblem[] {
  const problems: ProviderFormProblem[] = [];
  if (!draft.name.trim()) problems.push("nameRequired");
  if (!modelOfForm(draft)) problems.push("modelRequired");
  if (draft.keyId === null && newKeyMissing(draft.newKey, models)) problems.push("apiKeyRequired");
  if (draft.keyId === null && addressMissing(draft.newKey, models)) problems.push("baseUrlRequired");
  return problems;
}

/** 模型自己的几项（不含用哪把密钥） */
export function modelFields(draft: ProviderFormDraft): Omit<ProviderCreateRequest, "keyId"> & Omit<ProviderUpdateRequest, "keyId"> {
  return { name: draft.name.trim(), model: modelOfForm(draft), description: draft.description };
}
