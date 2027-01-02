import { AxiosError, type AxiosResponse } from "axios";
import { describe, expect, it } from "vitest";
import type { AIKey, ProviderModelInfo } from "@/api/ai-provider";
import { credentialsZh } from "@/i18n/locales/ui-credentials-zh";
import { credentialsJa } from "@/i18n/locales/ui-credentials-ja";
import { credentialsEn } from "@/i18n/locales/ui-credentials-en";
import { addressMissing, keyCreateBody, keyDraftOf, keyFailureText, keyLabel, keyRequirementOf, keyUpdateChanges, newKeyMissing, vendorName, vendorOptions } from "./ai-key-form";

const models = [
  { provider: "gemini", name: "Google Gemini", models: ["gemini-a"], keyRequirement: "required", baseUrlRequired: false, creatable: false },
  { provider: "openai", name: "OpenAI", models: ["gpt-a"], keyRequirement: "required", baseUrlRequired: false, creatable: true },
  { provider: "anthropic", name: "Anthropic Claude", models: ["claude-a"], keyRequirement: "clusterIdentity", baseUrlRequired: false, creatable: true },
  { provider: "ollama", name: "Ollama", models: ["q-a"], keyRequirement: "selfHosted", baseUrlRequired: false, creatable: true },
  { provider: "bedrock", name: "AWS Bedrock", models: ["b-a"], keyRequirement: "required", baseUrlRequired: false, creatable: false },
  { provider: "openai-compatible", name: "OpenAI-compatible", models: [], keyRequirement: "selfHosted", baseUrlRequired: true, creatable: true },
] as ProviderModelInfo[];

const saved = (over: Partial<AIKey> = {}): AIKey => ({ id: 4, name: "", provider: "openai", baseUrl: "https://api.example.com/v1", state: "set", masked: "sk-a****5678", usedBy: [], updatedAt: "2026-12-01T00:00:00Z", ...over });

const refusal = (status: number, data: unknown) => new AxiosError("x", undefined, undefined, undefined, { status, data } as AxiosResponse);

describe("vendorOptions", () => {
  it("新建只列可选的；编辑已接入的不可新建厂商时仍列出它自己（按清单的顺序）", () => {
    expect(vendorOptions(models, null).map((v) => v.provider)).toEqual(["openai", "anthropic", "ollama", "openai-compatible"]);
    expect(vendorOptions(models, "bedrock").map((v) => v.provider)).toEqual(["openai", "anthropic", "ollama", "bedrock", "openai-compatible"]);
  });
});

describe("要不要密钥", () => {
  it("按后端随清单给的 keyRequirement；清单里没有的厂商按必须填算", () => {
    const draft = keyDraftOf(null, "openai");
    expect(newKeyMissing(draft, models)).toBe(true);
    expect(newKeyMissing({ ...draft, apiKey: "k" }, models)).toBe(false);
    expect(newKeyMissing({ ...draft, provider: "anthropic" }, models)).toBe(false);
    expect(keyRequirementOf(models, "unknown")).toBe("required");
  });
});

describe("请求体", () => {
  it("编辑：密钥不回显，留空不传（不换）；地址空串照传（换回默认地址）", () => {
    const draft = keyDraftOf(saved({ name: "work" }), "anthropic");
    expect(draft).toEqual({ name: "work", provider: "openai", apiKey: "", baseUrl: "https://api.example.com/v1" });
    expect(keyUpdateChanges({ ...draft, baseUrl: " " })).toEqual({ name: "work", provider: "openai", baseUrl: "" });
    expect(keyUpdateChanges({ ...draft, apiKey: " new " }).apiKey).toBe("new");
  });
  it("新建：两侧空白去掉", () => {
    expect(keyCreateBody({ name: " a ", provider: "openai", apiKey: " k\n", baseUrl: "" })).toEqual({ name: "a", provider: "openai", apiKey: "k", baseUrl: "" });
  });
});

describe("keyLabel", () => {
  const copy = { state: { set: "", none: "none", unreadable: "unreadable", needed: "needed" }, vendorSelfHosted: "{name} (self-hosted)", vendorNotes: {} };
  it("厂商与掩码；有备注名的放最前，没有密钥的写明", () => {
    expect(keyLabel(saved(), models, copy)).toBe("OpenAI · sk-a****5678");
    expect(keyLabel(saved({ name: "work", state: "none", masked: "", provider: "anthropic" }), models, copy)).toBe("work · Anthropic Claude · none");
  });
  it("自己部署的在厂商名后面写明，说法按界面的语言；名字本身不分语言", () => {
    expect(keyLabel(saved({ state: "none", masked: "", provider: "ollama" }), models, copy)).toBe("Ollama (self-hosted) · none");
    expect([credentialsZh, credentialsJa, credentialsEn].map((c) => vendorName(models, "ollama", c.keys))).toEqual(["Ollama (本地部署)", "Ollama（セルフホスト）", "Ollama (self-hosted)"]);
    expect(vendorName(models, "openai", credentialsZh.keys)).toBe("OpenAI");
    expect(vendorName(models, "unknown", credentialsZh.keys)).toBe("unknown");
  });
});

describe("keyFailureText", () => {
  it("按原因代码写成话：还在用的列出是哪几个，字段写成表单上的叫法", () => {
    const zh = credentialsZh.keys;
    expect(keyFailureText(refusal(409, { field: "id", problem: "key_in_use", params: { models: ["甲", "乙"] } }), zh, "、")).toBe("还在用它的模型：甲、乙");
    expect(keyFailureText(refusal(400, { field: "name", problem: "too_long", params: { max: 80 } }), zh, "、")).toBe("备注名最多 80 个字");
    expect(keyFailureText(refusal(400, { field: "apiKey", problem: "secret_again" }), zh, "、")).toBe(zh.problems.secret_again);
  });
  it("没有代码、不认识的代码、不是请求错误：空串", () => {
    for (const error of [refusal(500, { error: "x" }), refusal(400, { field: "x", problem: "new_kind" }), new Error("x")]) expect(keyFailureText(error, credentialsZh.keys, "、")).toBe("");
  });
  it("三种语言都写全了后端会给的几种", () => {
    const codes = ["secret_again", "required", "address_required", "format", "has_credentials", "too_long", "not_allowed", "not_creatable", "key_in_use", "just_changed"];
    for (const copy of [credentialsZh, credentialsJa, credentialsEn]) {
      expect(codes.filter((code) => !copy.keys.problems[code])).toEqual([]);
      expect(["apiKey", "baseUrl", "name", "provider"].filter((field) => !copy.keys.fields[field])).toEqual([]);
    }
  });
});

describe("必须填接口地址的厂商", () => {
  it("没填就拦下，新建、修改都一样；别家可以不填", () => {
    const draft = { ...keyDraftOf(null, "openai-compatible"), baseUrl: " " };
    expect([addressMissing(draft, models), addressMissing({ ...draft, baseUrl: "http://llm.example.com" }, models), addressMissing({ ...draft, provider: "ollama" }, models)]).toEqual([true, false, false]);
  });
  it("名字后面写明是哪些服务，三种语言都有", () => {
    const names = [credentialsZh, credentialsJa, credentialsEn].map((c) => vendorName(models, "openai-compatible", c.keys));
    expect(names).toEqual(["OpenAI-compatible (vLLM、LM Studio 等)", "OpenAI-compatible（vLLM、LM Studio など）", "OpenAI-compatible (vLLM, LM Studio and others)"]);
  });
});
