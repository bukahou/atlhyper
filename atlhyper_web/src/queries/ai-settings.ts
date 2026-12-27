/**
 * AI 设置页的取数与写操作描述（Provider、角色分配、预算、调用记录、全局设置）
 *
 * 没有 datasource：工厂直接调用 api 层。读需要 ai.settings.read —— 有没有权限由调用方用 useCan 得到后
 * 传进来；没有权限时页面整页显示演示数据（由页面自己取，不经过这里）。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { createKey, createProvider, deleteKey, deleteProvider, getBudgets, listProviders, updateBudget, updateKey, updateProvider, updateProviderRoles, type AIKeyCreateRequest, type AIProvider, type AIRole, type BudgetUpdateRequest, type ProviderCreateRequest, type ProviderUpdateRequest } from "@/api/ai-provider";
import { getAutonomy, setAutonomy, type AutonomyUpdate } from "@/api/ai-autonomy";
import { getWritingLanguage, setWritingLanguage } from "@/api/ai-writing-language";
import { aiChatKeys, aiSettingsKeys } from "./keys";
import { listField } from "@/lib/unreadable";

// ============================================================
// 读
// ============================================================

/**
 * Provider 列表（连同各厂商的可选模型与全局设置，接口一次返回）。
 *
 * 页面上 Provider 列表、角色分配、预算里的「备用 Provider」都用它：同一个键，只请求一次。
 */
export function aiProvidersQuery(canViewAISettings: boolean) {
  return queryOptions({
    queryKey: aiSettingsKeys.providers(),
    queryFn: async ({ signal }) => (await listProviders(signal)).data,
    enabled: canViewAISettings,
  });
}

/** 各角色的预算与已用量 */
export function aiBudgetsQuery(canViewAISettings: boolean) {
  return queryOptions({
    queryKey: aiSettingsKeys.budgets(),
    queryFn: async ({ signal }) => listField((await getBudgets(signal)).data.data),
    enabled: canViewAISettings,
  });
}

// ============================================================
// 写
// ============================================================

/**
 * Provider 或角色分配变了：Provider 列表、角色总览、对话列表里的「有没有给对话分配模型」都跟着变。
 * 返回的 Promise 在重取完成后结束 —— 保存按钮转圈停下时，界面上已经是新数据。
 */
function invalidateProviderAssignments(client: QueryClient): Promise<unknown> {
  return Promise.all([
    client.invalidateQueries({ queryKey: aiSettingsKeys.providers() }),
    client.invalidateQueries({ queryKey: aiSettingsKeys.roles() }),
    client.invalidateQueries({ queryKey: aiChatKeys.conversations() }),
  ]);
}

/** 模型要用的密钥：已有的哪一把，或现在填的一把新的 */
export type KeyChoice = { keyId: number } | { newKey: AIKeyCreateRequest };

/** 带着密钥保存模型：填的是新的时先存密钥；模型没存成就把刚存的那把删掉，重试时不会多出一把 */
async function withKey<T>(key: KeyChoice, save: (keyId: number) => Promise<T>): Promise<T> {
  if ("keyId" in key) return save(key.keyId);
  const created = (await createKey(key.newKey)).data.id;
  try {
    return await save(created);
  } catch (error) {
    await deleteKey(created).catch(() => undefined); // 没删掉的留在密钥清单里看得到
    throw error;
  }
}

/** 接入模型 */
export function createAIProviderMutation() {
  return mutationOptions({
    mutationFn: ({ key, model }: { key: KeyChoice; model: Omit<ProviderCreateRequest, "keyId"> }) => withKey(key, (keyId) => createProvider({ ...model, keyId })),
    onSuccess: (_created, _newProvider, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

/** 修改模型：名字、模型名、说明、换用哪把密钥 */
export function updateAIProviderMutation() {
  return mutationOptions({
    mutationFn: ({ providerId, key, changes }: { providerId: number; key: KeyChoice; changes: Omit<ProviderUpdateRequest, "keyId"> }) =>
      withKey(key, (keyId) => updateProvider(providerId, { ...changes, keyId })),
    onSuccess: (_updated, _change, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

/** 新建（id 不给）或修改一把密钥：用着它的模型都跟着变 */
export function saveAIKeyMutation() {
  return mutationOptions({
    mutationFn: ({ id, body }: { id?: number; body: AIKeyCreateRequest }) => (id === undefined ? createKey(body) : updateKey(id, body)),
    onSuccess: (_saved, _change, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

/** 删一把没有模型在用的密钥 */
export function deleteAIKeyMutation() {
  return mutationOptions({
    mutationFn: (id: number) => deleteKey(id),
    onSettled: (_deleted, _error, _id, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

/** 删除 Provider */
export function deleteAIProviderMutation() {
  return mutationOptions({
    mutationFn: (providerId: number) => deleteProvider(providerId),
    onSuccess: (_deleted, _providerId, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

export interface AIRoleAssignment {
  role: AIRole;
  /** 分配给哪个 Provider；null = 不分配 */
  providerId: number | null;
  /** 当前的 Provider 列表（用来找出现在持有该角色的 Provider，以及各 Provider 已有的角色） */
  providers: AIProvider[];
}

/**
 * 把一个角色分配给某个 Provider（或取消分配）。
 *
 * 一个角色同一时间只能由一个 Provider 持有，所以分两步：先从现在的持有者身上拿掉，再加到新的 Provider 上。
 * 无论成败都重取：第一步成功、第二步失败时，界面要如实显示「该角色现在没人持有」。
 */
export function assignAIRoleMutation() {
  return mutationOptions({
    mutationFn: async ({ role, providerId, providers }: AIRoleAssignment) => {
      const currentHolder = providers.find((provider) => provider.roles?.includes(role));
      if (currentHolder) {
        await updateProviderRoles(
          currentHolder.id,
          currentHolder.roles.filter((heldRole) => heldRole !== role),
        );
      }
      const newHolder = providerId === null ? undefined : providers.find((provider) => provider.id === providerId);
      if (newHolder) {
        await updateProviderRoles(newHolder.id, [...(newHolder.roles ?? []).filter((heldRole) => heldRole !== role), role]);
      }
    },
    onSettled: (_result, _error, _assignment, _onMutateResult, context) => invalidateProviderAssignments(context.client),
  });
}

/** AtlHyper 能做到哪一步：档位、白名单与「限制」卡片的几项 */
export function aiAutonomyQuery(canViewAISettings: boolean) {
  return queryOptions({
    queryKey: aiSettingsKeys.autonomy(),
    queryFn: ({ signal }) => getAutonomy(signal),
    enabled: canViewAISettings,
  });
}

/** 改档位与白名单。档位会改深度分析的触发方式，所以预算（含触发方式）一起重取 */
export function updateAIAutonomyMutation() {
  return mutationOptions({
    mutationFn: (update: AutonomyUpdate) => setAutonomy(update),
    onSuccess: (saved, _update, _onMutateResult, context) => {
      context.client.setQueryData(aiSettingsKeys.autonomy(), saved);
      return context.client.invalidateQueries({ queryKey: aiSettingsKeys.budgets() });
    },
  });
}

/** 后台调查与复盘的写作语言（现在的、可选项） */
export function aiWritingLanguageQuery(canViewAISettings: boolean) {
  return queryOptions({
    queryKey: aiSettingsKeys.writingLanguage(),
    queryFn: ({ signal }) => getWritingLanguage(signal),
    enabled: canViewAISettings,
  });
}

/** 改写作语言：成功后用返回的样子替换缓存 */
export function updateAIWritingLanguageMutation() {
  return mutationOptions({
    mutationFn: (language: string) => setWritingLanguage(language),
    onSuccess: (saved, _language, _onMutateResult, context) => {
      context.client.setQueryData(aiSettingsKeys.writingLanguage(), saved);
    },
  });
}

/** 保存某个角色的预算。成功后等预算重取完才算结束 */
export function updateAIBudgetMutation() {
  return mutationOptions({
    mutationFn: ({ role, changes }: { role: string; changes: BudgetUpdateRequest }) => updateBudget(role, changes),
    onSuccess: (_saved, _change, _onMutateResult, context) =>
      context.client.invalidateQueries({ queryKey: aiSettingsKeys.budgets() }),
  });
}
