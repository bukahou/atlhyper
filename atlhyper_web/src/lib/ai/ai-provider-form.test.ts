import { describe, expect, it } from "vitest";
import type { AIKey, AIProvider, ProviderModelInfo } from "@/api/ai-provider";
import { initialProviderForm, keyOptions, modelFields, presetModelsOf, providerFormProblems, vendorOfDraft, withCustomModelToggled, withKeyChanged } from "./ai-provider-form";

const models = [
  { provider: "gemini", name: "Google Gemini", models: ["gemini-a", "gemini-b"], keyRequirement: "required", baseUrlRequired: false, creatable: false },
  { provider: "openai", name: "OpenAI", models: ["gpt-a"], keyRequirement: "required", baseUrlRequired: false, creatable: true },
  { provider: "anthropic", name: "Anthropic Claude", models: ["claude-a", "claude-b"], keyRequirement: "clusterIdentity", baseUrlRequired: false, creatable: true },
  { provider: "ollama", name: "Ollama", models: [], keyRequirement: "selfHosted", baseUrlRequired: false, creatable: true },
] as ProviderModelInfo[];

const key = (id: number, provider: AIKey["provider"]): AIKey => ({ id, name: "", provider, baseUrl: "", state: "set", masked: "****", usedBy: [], updatedAt: "" });
const keys = [key(1, "anthropic"), key(2, "openai"), key(3, "gemini")];

const savedProvider = (over: Partial<AIProvider>): AIProvider => ({ id: 1, name: "main", keyId: 2, provider: "openai", model: "gpt-a", description: "desc", ...over }) as AIProvider;

describe("initialProviderForm", () => {
  it("新建：先选最近加的、还能用来接模型的那把密钥，与那家的第一个预设模型", () => {
    expect(initialProviderForm(null, keys, models, "anthropic")).toMatchObject({ keyId: 2, model: "gpt-a", name: "", useCustomModel: false });
  });
  it("一把密钥都没有：填新的，厂商用后端给的默认", () => {
    const draft = initialProviderForm(null, [], models, "anthropic");
    expect(draft).toMatchObject({ keyId: null, model: "claude-a", newKey: { provider: "anthropic", apiKey: "" } });
    expect(vendorOfDraft(draft, [])).toBe("anthropic");
  });
  it("编辑：按已有的填；已存的模型不在预设列表里时当作手填", () => {
    expect(initialProviderForm(savedProvider({}), keys, models, "anthropic")).toMatchObject({ name: "main", keyId: 2, model: "gpt-a", useCustomModel: false });
    expect(initialProviderForm(savedProvider({ model: "my-finetune" }), keys, models, "anthropic")).toMatchObject({ model: "", customModel: "my-finetune", useCustomModel: true });
  });
});

describe("keyOptions", () => {
  it("新建时不可选的厂商：新建不列它的密钥；编辑它自己的模型时列", () => {
    expect(keyOptions(keys, models, null).map((k) => k.id)).toEqual([1, 2]);
    expect(keyOptions(keys, models, savedProvider({ provider: "gemini", keyId: 3 })).map((k) => k.id)).toEqual([1, 2, 3]);
  });
});

describe("withKeyChanged", () => {
  const draft = initialProviderForm(null, keys, models, "anthropic");
  it("换成别家的密钥：预设模型不是这家的就换成这家的第一个；同一家的不动", () => {
    expect(withKeyChanged(draft, { keyId: 1 }, keys, models)).toMatchObject({ keyId: 1, model: "claude-a" });
    const claude = { ...withKeyChanged(draft, { keyId: 1 }, keys, models), model: "claude-b" };
    expect(withKeyChanged(claude, { keyId: null, newKey: { ...claude.newKey, provider: "anthropic" } }, keys, models)).toMatchObject({ keyId: null, model: "claude-b" });
  });
  it("手填的模型不动；换到没有预设列表的厂商时清空，不把别家的型号悄悄带过去", () => {
    expect(withKeyChanged({ ...draft, useCustomModel: true, customModel: "x" }, { keyId: 1 }, keys, models)).toMatchObject({ customModel: "x", model: "gpt-a" });
    const typed = withKeyChanged(draft, { keyId: null, newKey: { ...draft.newKey, provider: "ollama" } }, keys, models);
    expect(typed).toMatchObject({ model: "" });
    expect(providerFormProblems({ ...typed, name: "a" }, models)).toEqual(["modelRequired"]);
  });
});

describe("withCustomModelToggled / presetModelsOf", () => {
  it("关掉手填回到当前厂商的第一个预设模型；没有登记的厂商返回空列表", () => {
    const custom = { ...initialProviderForm(null, keys, models, "anthropic"), useCustomModel: true, model: "" };
    expect(withCustomModelToggled(custom, false, keys, models)).toMatchObject({ useCustomModel: false, model: "gpt-a" });
    expect(presetModelsOf(models, "unknown")).toEqual([]);
  });
});

describe("providerFormProblems / 请求体", () => {
  const blank = initialProviderForm(null, keys, models, "anthropic");
  it("名称、模型必填；填新密钥时按那家的要求", () => {
    expect(providerFormProblems({ ...blank, model: "" }, models)).toEqual(["nameRequired", "modelRequired"]);
    const fresh = { ...blank, name: "a", keyId: null };
    expect(providerFormProblems({ ...fresh, newKey: { ...fresh.newKey, provider: "openai" } }, models)).toEqual(["apiKeyRequired"]);
    const needsAddress = models.map((entry) => ({ ...entry, baseUrlRequired: entry.provider === "anthropic" }));
    expect(providerFormProblems(fresh, needsAddress)).toEqual(["baseUrlRequired"]);
    expect(providerFormProblems(fresh, models)).toEqual([]);
  });
  it("手填模型优先，不带密钥的东西", () => {
    expect(modelFields({ ...blank, name: " a ", useCustomModel: true, customModel: " m-x " })).toEqual({ name: "a", model: "m-x", description: "" });
  });
});
