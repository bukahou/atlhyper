import type { AIProvider, AIProviderKind, ProviderCreateRequest, ProviderModelInfo, ProviderUpdateRequest } from "@/api/ai-provider";

/** Provider 表单里正在编辑的值 */
interface ProviderFormDraft {
  name: string;
  provider: AIProviderKind;
  /** 只放用户新输入的 key：已存的 key 不回显，编辑时留空 = 保持不变 */
  apiKey: string;
  /** 从预设列表里选的模型 */
  model: string;
  /** 手填的模型名（预设列表里没有时用） */
  customModel: string;
  useCustomModel: boolean;
  baseUrl: string;
  description: string;
}

/** 某个厂商的预设模型列表 */
export function presetModelsOf(models: ProviderModelInfo[], provider: string): string[] {
  return models.find((entry) => entry.provider === provider)?.models ?? [];
}

/**
 * 厂商下拉里列哪几家：新建时只列后端说新建时可选的；编辑已接入的不可新建厂商时，另列出它自己（按清单的顺序），
 * 换成别家时只能换成可新建的（规则在后端，这里照着 creatable 列）
 */
export function vendorOptions(models: ProviderModelInfo[], editing: AIProvider | null): ProviderModelInfo[] {
  return models.filter((entry) => entry.creatable || entry.provider === editing?.provider);
}

/** 打开弹窗时的表单：编辑时按已有的 Provider 填，新建时给一张带默认厂商（后端随列表给）与它第一个模型的空表 */
export function initialProviderForm(
  editingProvider: AIProvider | null,
  models: ProviderModelInfo[],
  defaultProvider: AIProviderKind,
): ProviderFormDraft {
  if (editingProvider === null) {
    return {
      name: "",
      provider: defaultProvider,
      apiKey: "",
      model: presetModelsOf(models, defaultProvider)[0] ?? "",
      customModel: "",
      useCustomModel: false,
      baseUrl: "",
      description: "",
    };
  }
  // 已存的模型不在预设列表里：当作手填的模型显示
  const isPresetModel = presetModelsOf(models, editingProvider.provider).includes(editingProvider.model);
  return {
    name: editingProvider.name,
    provider: editingProvider.provider,
    apiKey: "",
    model: isPresetModel ? editingProvider.model : "",
    customModel: isPresetModel ? "" : editingProvider.model,
    useCustomModel: !isPresetModel,
    baseUrl: editingProvider.baseUrl || "",
    description: editingProvider.description,
  };
}

/**
 * 换了厂商之后的表单：选中的预设模型不属于新厂商时，换成新厂商的第一个预设模型。
 * 手填模型时不动（手填的名字与厂商的预设列表无关）。
 */
export function withProviderVendor(
  draft: ProviderFormDraft,
  provider: AIProviderKind,
  models: ProviderModelInfo[],
): ProviderFormDraft {
  const presets = presetModelsOf(models, provider);
  const keepsModel = draft.useCustomModel || presets.length === 0 || presets.includes(draft.model);
  return { ...draft, provider, model: keepsModel ? draft.model : presets[0] };
}

/** 切换「手填模型」：关掉手填时回到当前厂商的第一个预设模型 */
export function withCustomModelToggled(
  draft: ProviderFormDraft,
  useCustomModel: boolean,
  models: ProviderModelInfo[],
): ProviderFormDraft {
  const presets = presetModelsOf(models, draft.provider);
  return {
    ...draft,
    useCustomModel,
    model: !useCustomModel && presets.length > 0 ? presets[0] : draft.model,
  };
}

/** 新建时对密钥的要求（后端随厂商清单给）；清单里没有的厂商按必须填算 */
export function keyRequirementOf(models: ProviderModelInfo[], provider: string): ProviderModelInfo["keyRequirement"] {
  return models.find((entry) => entry.provider === provider)?.keyRequirement ?? "required";
}

export function apiKeyRequired(models: ProviderModelInfo[], provider: string): boolean {
  return keyRequirementOf(models, provider) === "required";
}

/** 表单里实际选中的模型名（手填优先） */
function modelOfForm(draft: ProviderFormDraft): string {
  return (draft.useCustomModel ? draft.customModel : draft.model).trim();
}

type ProviderFormProblem = "nameRequired" | "modelRequired" | "apiKeyRequired";

/** 表单的问题；空数组 = 可以保存。新建时需要密钥的厂商必须填，编辑时留空 = 保持原有密钥 */
export function providerFormProblems(
  draft: ProviderFormDraft,
  editing: AIProvider | null,
  models: ProviderModelInfo[],
): ProviderFormProblem[] {
  const problems: ProviderFormProblem[] = [];
  if (!draft.name.trim()) problems.push("nameRequired");
  if (!modelOfForm(draft)) problems.push("modelRequired");
  if (!editing && !draft.apiKey.trim() && apiKeyRequired(models, draft.provider)) problems.push("apiKeyRequired");
  return problems;
}

/** 新建的请求体 */
export function providerCreateBody(draft: ProviderFormDraft): ProviderCreateRequest {
  return {
    name: draft.name.trim(),
    provider: draft.provider,
    apiKey: draft.apiKey.trim(),
    model: modelOfForm(draft),
    baseUrl: draft.baseUrl.trim() || undefined,
    description: draft.description,
  };
}

/** 编辑的请求体：密钥留空不传（保持原有）；地址传空串 = 清空，恢复默认地址 */
export function providerUpdateChanges(draft: ProviderFormDraft): ProviderUpdateRequest {
  const apiKey = draft.apiKey.trim();
  return {
    name: draft.name.trim(),
    provider: draft.provider,
    model: modelOfForm(draft),
    baseUrl: draft.baseUrl.trim(),
    description: draft.description,
    ...(apiKey ? { apiKey } : {}),
  };
}
