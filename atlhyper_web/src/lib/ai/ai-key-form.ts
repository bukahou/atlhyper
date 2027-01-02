/**
 * 模型密钥表单（纯函数）：一家厂商的一把密钥，连同它发往的地址。
 * 密钥只写不读：编辑时留空 = 不换；换了去处要不要重新填由后端判（没填时它回 secret_again，见 keyFailureText）
 */
import { isAxiosError } from "axios";
import type { AIKey, AIKeyCreateRequest, AIProviderKind, ProviderModelInfo } from "@/api/ai-provider";
import { fill } from "@/lib/format/template";

export interface KeyDraft {
  /** 备注名，可空 */
  name: string;
  provider: AIProviderKind;
  /** 只放用户新输入的 */
  apiKey: string;
  baseUrl: string;
}

export function keyDraftOf(editing: AIKey | null, defaultProvider: AIProviderKind): KeyDraft {
  if (editing === null) return { name: "", provider: defaultProvider, apiKey: "", baseUrl: "" };
  return { name: editing.name, provider: editing.provider, apiKey: "", baseUrl: editing.baseUrl };
}

/**
 * 厂商下拉里列哪几家：新建时只列后端说新建时可选的；编辑已接入的不可新建厂商时，另列出它自己（按清单的顺序），
 * 换成别家时只能换成可新建的（规则在后端，这里照着 creatable 列）
 */
export function vendorOptions(models: ProviderModelInfo[], current: string | null): ProviderModelInfo[] {
  return models.filter((entry) => entry.creatable || entry.provider === current);
}

/** 厂商名字后面按界面的语言写的说明（keys 那一段文字）：vendorNotes 是某一家自己的，没有的看是不是自己部署的 */
export interface VendorCopy {
  vendorSelfHosted: string;
  vendorNotes: Record<string, string>;
}

/** 厂商怎么叫：后端给的名字不分语言，说明按界面的语言写在后面；清单里没有的照原样 */
export function vendorName(models: ProviderModelInfo[], vendor: string, copy: VendorCopy): string {
  const found = models.find((entry) => entry.provider === vendor);
  if (!found) return vendor;
  const note = copy.vendorNotes[vendor] ?? (found.keyRequirement === "selfHosted" ? copy.vendorSelfHosted : "{name}");
  return fill(note, { name: found.name });
}

/** 新建时对密钥的要求（后端随厂商清单给）；清单里没有的厂商按必须填算 */
export function keyRequirementOf(models: ProviderModelInfo[], provider: string): ProviderModelInfo["keyRequirement"] {
  return models.find((entry) => entry.provider === provider)?.keyRequirement ?? "required";
}

/** 新建时这家必须填密钥而没填 */
export function newKeyMissing(draft: KeyDraft, models: ProviderModelInfo[]): boolean {
  return draft.apiKey.trim() === "" && keyRequirementOf(models, draft.provider) === "required";
}

/** 这家必须填接口地址（后端随厂商清单给） */
export function baseUrlRequiredOf(models: ProviderModelInfo[], provider: string): boolean {
  return models.find((entry) => entry.provider === provider)?.baseUrlRequired ?? false;
}

/** 这家必须填接口地址而没填（新建、修改都一样） */
export function addressMissing(draft: KeyDraft, models: ProviderModelInfo[]): boolean {
  return draft.baseUrl.trim() === "" && baseUrlRequiredOf(models, draft.provider);
}

/** 下拉与卡片里怎么叫一把密钥：厂商、掩码（没有密钥时写明），有备注名的放最前 */
export function keyLabel(key: AIKey, models: ProviderModelInfo[], copy: VendorCopy & { state: Record<AIKey["state"], string> }): string {
  return [key.name, vendorName(models, key.provider, copy), key.state === "set" ? key.masked : copy.state[key.state]].filter(Boolean).join(" · ");
}

export function keyCreateBody(draft: KeyDraft): AIKeyCreateRequest {
  return { name: draft.name.trim(), provider: draft.provider, apiKey: draft.apiKey.trim(), baseUrl: draft.baseUrl.trim() };
}

/** 密钥留空不传（不换）；地址传空串 = 换回这家的默认地址 */
export function keyUpdateChanges(draft: KeyDraft): AIKeyCreateRequest {
  const apiKey = draft.apiKey.trim();
  return { name: draft.name.trim(), provider: draft.provider, baseUrl: draft.baseUrl.trim(), ...(apiKey ? { apiKey } : {}) };
}

/** 后端说哪一项不合格 → 话；没有原因代码、或代码不认识时为空串 */
export function keyFailureText(error: unknown, copy: { problems: Record<string, string>; fields: Record<string, string> }, listSeparator: string): string {
  if (!isAxiosError(error)) return "";
  const body = error.response?.data as { field?: unknown; problem?: unknown; params?: { max?: unknown; models?: unknown } } | undefined;
  const template = typeof body?.problem === "string" ? copy.problems[body.problem] : undefined;
  if (!template) return "";
  const { max, models } = body?.params ?? {};
  return fill(template, { field: copy.fields[String(body?.field)] ?? "", max: Number(max), models: Array.isArray(models) ? models.map(String).join(listSeparator) : "" });
}
