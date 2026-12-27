/**
 * AI 设置页的演示数据（无 ai.settings.read 权限时整页展示，均为虚构）
 */
import type { ProviderListResponse, RoleBudget, RoleOverview } from "@/api/ai-provider";
import type { AIWritingLanguage } from "@/api/ai-writing-language";
import type { AIAutonomy } from "@/api/ai-autonomy";

// Mock: 角色总览
export const mockRolesOverview: RoleOverview[] = [
  {
    role: "background",
    roleName: "Background Analysis",
    provider: { id: 1, name: "Gemini 本番", model: "gemini-2.0-flash", contextWindow: 1048576 },
  },
  {
    role: "chat",
    roleName: "AI Chat",
    provider: { id: 1, name: "Gemini 本番", model: "gemini-2.0-flash", contextWindow: 1048576 },
  },
  {
    role: "analysis",
    roleName: "Deep Analysis",
    provider: null,
  },
];

// Mock: 角色预算
export const mockBudgets: RoleBudget[] = [
  {
    role: "background",
    dailyInputTokenLimit: 500000,
    dailyOutputTokenLimit: 100000,
    dailyCallLimit: 50,
    dailyInputTokensUsed: 234567,
    dailyOutputTokensUsed: 45678,
    dailyCallsUsed: 23,
    dailyCacheReadTokensUsed: 1890000,
    dailyResetAt: "2026-03-13T00:00:00+09:00",
    monthlyInputTokenLimit: 10000000,
    monthlyOutputTokenLimit: 2000000,
    monthlyCallLimit: 1000,
    monthlyInputTokensUsed: 4567890,
    monthlyOutputTokensUsed: 890123,
    monthlyCallsUsed: 456, monthlyCacheReadTokensUsed: 10234567, monthlyInputTone: "", monthlyOutputTone: "",
    monthlyResetAt: "2026-04-01T00:00:00+09:00",
    autoTriggerMinSeverity: "high",
    autoTriggerMode: "auto",
    fallbackProviderId: 2,
    provider: { id: 1, name: "Gemini 本番", model: "gemini-2.0-flash" },
  },
  {
    role: "chat",
    dailyInputTokenLimit: 200000,
    dailyOutputTokenLimit: 50000,
    dailyCallLimit: 30,
    dailyInputTokensUsed: 87654,
    dailyOutputTokensUsed: 12345,
    dailyCallsUsed: 8,
    dailyCacheReadTokensUsed: 650000,
    dailyResetAt: "2026-03-13T00:00:00+09:00",
    monthlyInputTokenLimit: 5000000,
    monthlyOutputTokenLimit: 1000000,
    monthlyCallLimit: 500,
    monthlyInputTokensUsed: 1234567,
    monthlyOutputTokensUsed: 234567,
    monthlyCallsUsed: 120, monthlyCacheReadTokensUsed: 3456789, monthlyInputTone: "", monthlyOutputTone: "",
    monthlyResetAt: "2026-04-01T00:00:00+09:00",
    autoTriggerMinSeverity: "off",
    autoTriggerMode: "manual",
    fallbackProviderId: null,
    provider: { id: 1, name: "Gemini 本番", model: "gemini-2.0-flash" },
  },
  {
    role: "analysis",
    dailyInputTokenLimit: 1000000,
    dailyOutputTokenLimit: 200000,
    dailyCallLimit: 20,
    dailyInputTokensUsed: 0,
    dailyOutputTokensUsed: 0,
    dailyCallsUsed: 0,
    dailyCacheReadTokensUsed: 0,
    dailyResetAt: "2026-03-13T00:00:00+09:00",
    monthlyInputTokenLimit: 20000000,
    monthlyOutputTokenLimit: 4000000,
    monthlyCallLimit: 400,
    monthlyInputTokensUsed: 0,
    monthlyOutputTokensUsed: 0,
    monthlyCallsUsed: 0, monthlyCacheReadTokensUsed: 0, monthlyInputTone: "", monthlyOutputTone: "",
    monthlyResetAt: "2026-04-01T00:00:00+09:00",
    autoTriggerMinSeverity: "critical",
    autoTriggerMode: "schedule",
    scheduleStartTime: "02:00",
    scheduleEndTime: "06:00",
    fallbackProviderId: null,
    provider: null,
  },
];

export const mockProviderList: ProviderListResponse = {
  providers: [
    {
      id: 1,
      name: "Gemini 本番",
      keyId: 1,
      provider: "gemini",
      model: "gemini-2.0-flash",
      description: "本番環境用",
      apiKeyMasked: "AIza****1234",
      keyState: "set",
      roles: ["background", "chat"],
      contextWindowOverride: 0,
      status: "active",
      totalRequests: 1234,
      totalTokens: 456789,
      totalCost: 12.34,
      lastUsedAt: "2026-01-26T10:30:00Z",
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-26T10:30:00Z",
    },
    {
      id: 2,
      name: "OpenAI 予備",
      keyId: 2,
      provider: "openai",
      model: "gpt-4o",
      description: "バックアップ用",
      apiKeyMasked: "sk-****5678",
      keyState: "set",
      roles: [],
      contextWindowOverride: 0,
      status: "unknown",
      totalRequests: 0,
      totalTokens: 0,
      totalCost: 0,
      createdAt: "2026-01-15T00:00:00Z",
      updatedAt: "2026-01-15T00:00:00Z",
    },
  ],
  keys: [
    { id: 1, name: "", provider: "gemini", baseUrl: "", state: "set", masked: "AIza****1234", usedBy: [{ id: 1, name: "Gemini 本番", model: "gemini-2.0-flash" }], updatedAt: "2026-01-01T00:00:00Z" },
    { id: 2, name: "", provider: "openai", baseUrl: "", state: "set", masked: "sk-****5678", usedBy: [{ id: 2, name: "OpenAI 予備", model: "gpt-4o" }], updatedAt: "2026-01-15T00:00:00Z" },
  ],
  settings: {
    chatReady: true,
  },
  models: [
    {
      provider: "gemini",
      name: "Google Gemini",
      keyRequirement: "required",
      creatable: false,
      models: ["gemini-2.0-flash", "gemini-2.0-flash-thinking-exp", "gemini-1.5-pro"],
    },
    {
      provider: "openai",
      name: "OpenAI",
      keyRequirement: "required",
      creatable: true,
      models: ["gpt-4o", "gpt-4o-mini", "gpt-4-turbo"],
    },
    {
      provider: "anthropic",
      name: "Anthropic Claude",
      keyRequirement: "clusterIdentity",
      creatable: true,
      models: [
        "claude-sonnet-4-20250514",
        "claude-opus-4-5-20251101",
        "claude-3-5-sonnet-20241022",
        "claude-3-5-haiku-20241022",
        "claude-3-opus-20240229",
        "claude-3-haiku-20240307",
      ],
    },
    {
      provider: "bedrock",
      name: "AWS Bedrock",
      keyRequirement: "required",
      creatable: false,
      models: ["qwen.qwen3-235b-a22b-2507-v1:0", "openai.gpt-oss-120b-1:0", "minimax.minimax-m2.5"],
    },
  ],
  defaultProvider: "anthropic",
};

// Mock: AtlHyper 能做到哪一步（演示：批准后动手，白名单里一条）
export const mockAutonomy: AIAutonomy = {
  level: 2,
  levels: [
    { level: 0, modelUse: "on_request" },
    { level: 1, modelUse: "automatic" },
    { level: 2, modelUse: "automatic" },
    { level: 3, modelUse: "automatic" },
  ],
  triggerMode: "auto",
  levelWhenManual: 0,
  levelWhenAuto: 2,
  allowlist: [{ change: "restart", targetKinds: ["Deployment"], namespaces: ["web"] }],
  allowedChanges: ["restart", "scale"],
  protectedNamespaces: ["kube-*", "atlhyper", "atlhyper-*"],
  allowedTargets: [
    { change: "restart", targetKinds: ["Deployment", "StatefulSet", "DaemonSet"] },
    { change: "scale", targetKinds: ["Deployment", "StatefulSet"] },
  ],
  limits: { maxRounds: 8, maxToolsPerRound: 5, toolTimeoutSeconds: 30, chatMinLevel: 1, maxTargetsPerRun: 1, watchMinutes: 10, reinvestigateAfterSeconds: 21600, autoInvestigationsPerDay: 3, maxAutoInvestigations: 3 },
  updatedAt: "",
  updatedBy: "",
};

// Mock: 后台调查与复盘的写作语言（演示：中文）
export const mockWritingLanguage: AIWritingLanguage = { language: "zh", default: "zh", options: ["zh", "ja", "en"] };
