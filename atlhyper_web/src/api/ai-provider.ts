// atlhyper_web/src/api/ai-provider.ts
// AI Provider Management API

import { get, post, put, del } from "./request";
import type { components } from "@/types/api.gen";

// ============================================================
// Types
// ============================================================

export type AIProvider = components["schemas"]["AIProvider"];

export type AISettings = components["schemas"]["AISettings"];

export type ProviderModelInfo = components["schemas"]["AIProviderModelInfo"];

export type ProviderListResponse = components["schemas"]["AIProviderListResponse"];

/** 支持的厂商（规格里的枚举，与后端清单由测试核对一致） */
export type AIProviderKind = components["schemas"]["AIProvider"]["provider"];

/** 新建模型的请求体（类型由 api/openapi.yaml 生成） */
export type ProviderCreateRequest = components["schemas"]["AIProviderCreateRequest"];

export interface ProviderUpdateRequest {
  name?: string;
  provider?: string;
  apiKey?: string;
  model?: string;
  baseUrl?: string;
  description?: string;
}

export interface RoleOverview {
  role: string;
  roleName: string;
  provider: {
    id: number;
    name: string;
    model: string;
    contextWindow: number;
  } | null;
}

/** 一个用途的预算：限额、已用、自动触发设置、现在持有它的模型（类型由 api/openapi.yaml 生成） */
export type RoleBudget = components["schemas"]["AIRoleBudget"];

/** 模型的用途（规格里的枚举，与后端清单由测试核对一致） */
export type AIRole = RoleBudget["role"];

export interface BudgetUpdateRequest {
  dailyInputTokenLimit?: number;
  dailyOutputTokenLimit?: number;
  dailyCallLimit?: number;
  monthlyInputTokenLimit?: number;
  monthlyOutputTokenLimit?: number;
  monthlyCallLimit?: number;
  autoTriggerMinSeverity?: string;
  autoTriggerMode?: string;
  scheduleStartTime?: string;
  scheduleEndTime?: string;
  fallbackProviderId?: number | null;
}

export interface AISettingsUpdateRequest {
  toolTimeout?: number;
}

export interface AIReportItem {
  id: number;
  incidentId: string;
  clusterId: string;
  role: string;
  trigger: string;
  summary: string;
  providerName: string;
  model: string;
  inputTokens: number;
  outputTokens: number;
  durationMs: number;
  createdAt: string;
}

// ============================================================
// API Functions
// ============================================================

// プロバイダー一覧取得
export function listProviders(signal?: AbortSignal) {
  return get<ProviderListResponse>("/api/v2/ai/providers", undefined, signal);
}

// プロバイダー作成
export function createProvider(data: ProviderCreateRequest) {
  return post<AIProvider>("/api/v2/ai/providers", data);
}

// プロバイダー更新
export function updateProvider(id: number, data: ProviderUpdateRequest) {
  return put<AIProvider>(`/api/v2/ai/providers/${id}`, data);
}

// プロバイダー削除
export function deleteProvider(id: number) {
  return del<{ status: string }>(`/api/v2/ai/providers/${id}`);
}

// AI 設定取得
export function getAISettings(signal?: AbortSignal) {
  return get<AISettings>("/api/v2/ai/settings", undefined, signal);
}

// 角色分配
export function updateProviderRoles(id: number, roles: AIRole[]) {
  return put<{ message: string; roles: string[] }>(
    `/api/v2/ai/providers/${id}/roles`,
    { roles }
  );
}

// 角色预算列表
export function getBudgets(signal?: AbortSignal) {
  return get<{ message: string; data: RoleBudget[] }>("/api/v2/ai/budgets", undefined, signal);
}

// 角色预算更新
export function updateBudget(role: string, data: BudgetUpdateRequest) {
  return put<{ message: string; role: string }>(
    `/api/v2/ai/budgets/${encodeURIComponent(role)}`,
    data
  );
}
