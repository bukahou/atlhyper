import { describe, expect, it } from "vitest";
import type { AIProvider, ProviderModelInfo } from "@/api/ai-provider";
import { initialProviderForm, presetModelsOf, providerCreateBody, providerFormProblems, providerUpdateChanges, withCustomModelToggled, withProviderVendor } from "./ai-provider-form";

const models = [
  { provider: "gemini", models: ["gemini-a", "gemini-b"], keyRequirement: "required" },
  { provider: "openai", models: ["gpt-a"], keyRequirement: "required" },
  { provider: "anthropic", models: ["claude-a"], keyRequirement: "clusterIdentity" },
  { provider: "ollama", models: [], keyRequirement: "selfHosted" },
] as unknown as ProviderModelInfo[];

function savedProvider(overrides: Partial<AIProvider>): AIProvider {
  return {
    id: 1,
    name: "main",
    provider: "openai",
    model: "gpt-a",
    baseUrl: "",
    description: "desc",
    ...overrides,
  } as AIProvider;
}

describe("initialProviderForm", () => {
  it("新建：后端给的默认厂商 + 它的第一个预设模型，其余为空", () => {
    expect(initialProviderForm(null, models, "anthropic")).toEqual({
      name: "",
      provider: "anthropic",
      apiKey: "",
      model: "claude-a",
      customModel: "",
      useCustomModel: false,
      baseUrl: "",
      description: "",
    });
  });

  it("编辑：按已有的 Provider 填，key 不回显", () => {
    const draft = initialProviderForm(savedProvider({}), models, "anthropic");
    expect(draft).toMatchObject({ name: "main", provider: "openai", model: "gpt-a", useCustomModel: false, apiKey: "" });
  });

  it("编辑：已存的模型不在预设列表里时当作手填", () => {
    const draft = initialProviderForm(savedProvider({ model: "my-finetune" }), models, "anthropic");
    expect(draft).toMatchObject({ model: "", customModel: "my-finetune", useCustomModel: true });
  });
});

describe("withProviderVendor", () => {
  const draft = initialProviderForm(null, models, "gemini");

  it("换厂商后预设模型不属于新厂商 → 换成新厂商的第一个", () => {
    expect(withProviderVendor(draft, "openai", models)).toMatchObject({ provider: "openai", model: "gpt-a" });
  });

  it("手填模型、或新厂商没有预设列表时不动模型", () => {
    const custom = { ...draft, useCustomModel: true, customModel: "x" };
    expect(withProviderVendor(custom, "openai", models)).toMatchObject({ provider: "openai", model: "gemini-a" });
    expect(withProviderVendor(draft, "ollama", models)).toMatchObject({ provider: "ollama", model: "gemini-a" });
  });
});

describe("withCustomModelToggled / presetModelsOf", () => {
  it("关掉手填回到当前厂商的第一个预设模型；打开手填不动预设模型", () => {
    const custom = { ...initialProviderForm(null, models, "gemini"), useCustomModel: true, model: "" };
    expect(withCustomModelToggled(custom, false, models)).toMatchObject({ useCustomModel: false, model: "gemini-a" });
    expect(withCustomModelToggled(initialProviderForm(null, models, "gemini"), true, models)).toMatchObject({
      useCustomModel: true,
      model: "gemini-a",
    });
  });

  it("没有登记的厂商返回空列表", () => {
    expect(presetModelsOf(models, "unknown")).toEqual([]);
  });
});

describe("providerFormProblems / 请求体", () => {
  const blank = initialProviderForm(null, models, "gemini");
  it("新建：名称、模型必填；需要密钥的厂商必须填密钥", () => {
    expect(providerFormProblems({ ...blank, name: " " }, null, models)).toEqual(["nameRequired", "apiKeyRequired"]);
    expect(providerFormProblems({ ...blank, name: "a", provider: "ollama", model: "", customModel: "", useCustomModel: true }, null, models)).toEqual(["modelRequired"]);
    expect(providerFormProblems({ ...blank, name: "a", apiKey: "k" }, null, models)).toEqual([]);
    expect(providerFormProblems({ ...blank, name: "a", provider: "anthropic", model: "claude-a" }, null, models)).toEqual([]);
  });
  it("编辑：密钥留空 = 保持原有，不算问题；请求体里也不带密钥", () => {
    const editing = savedProvider({ provider: "gemini", model: "gemini-a" });
    const draft = initialProviderForm(editing, models, "gemini");
    expect(providerFormProblems(draft, editing, models)).toEqual([]);
    expect(providerUpdateChanges(draft)).not.toHaveProperty("apiKey");
    expect(providerUpdateChanges({ ...draft, apiKey: " new " }).apiKey).toBe("new");
  });
  it("编辑时地址传空串（清空），新建时空地址不传", () => {
    const draft = { ...blank, name: "a", apiKey: "k", baseUrl: "  " };
    expect(providerCreateBody(draft).baseUrl).toBeUndefined();
    expect(providerUpdateChanges(draft).baseUrl).toBe("");
  });
  it("手填模型优先", () => {
    expect(providerCreateBody({ ...blank, name: "a", apiKey: "k", useCustomModel: true, customModel: " m-x " }).model).toBe("m-x");
  });
});
