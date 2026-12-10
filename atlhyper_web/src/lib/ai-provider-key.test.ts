import { describe, expect, it } from "vitest";
import type { ProviderModelInfo } from "@/api/ai-provider";
import { apiKeyRequired, keyRequirementOf } from "./ai-provider-form";

const models = [
  { provider: "openai", models: [], keyRequirement: "required" },
  { provider: "anthropic", models: [], keyRequirement: "clusterIdentity" },
  { provider: "ollama", models: [], keyRequirement: "selfHosted" },
] as unknown as ProviderModelInfo[];

describe("apiKeyRequired / keyRequirementOf", () => {
  it("要不要密钥按后端随清单给的 keyRequirement", () => {
    expect(apiKeyRequired(models, "openai")).toBe(true);
    expect(apiKeyRequired(models, "anthropic")).toBe(false);
    expect(apiKeyRequired(models, "ollama")).toBe(false);
    expect(keyRequirementOf(models, "anthropic")).toBe("clusterIdentity");
  });

  it("清单里没有的厂商按必须填算", () => {
    expect(apiKeyRequired(models, "gemini")).toBe(true);
  });
});
