/**
 * AI Chat API
 *
 * CRUD 操作使用 Axios (走统一拦截器)
 * SSE 流式对话使用原生 fetch + ReadableStream (Axios 不支持 SSE)
 */

import { del, get, post } from "./request";
import { session, SESSION_EXPIRED_CODE } from "./session";
import { env } from "@/config/env";
import type { components } from "@/types/api.gen";
import { Conversation, Message, StreamSegment, ChatDone } from "@/types/ai-chat";
import { readChatStream, type ChatStreamFailure } from "@/lib/chat-sse";
import { deviceTimeZone } from "@/ui/format/time";

// ============================================================
// CRUD 接口
// ============================================================

/** 对话列表与「多少天没再提问的对话会自动删除」 */
export type ConversationList = Omit<components["schemas"]["AIConversationListResponse"], "conversations"> & { conversations: Conversation[] };

/** 获取对话列表 */
export function getConversations(limit = 20, offset = 0, signal?: AbortSignal) {
  return get<ConversationList>("/api/v2/ai/conversations", { limit, offset }, signal);
}

/** 创建对话 */
export function createConversation(clusterId: string, title?: string) {
  return post<Conversation>("/api/v2/ai/conversations", {
    clusterId: clusterId,
    title: title || "新对话",
  });
}

/** 删除自己的一个对话（连同消息；要 ai.conversation.delete，记审计） */
export function deleteConversation(conversationId: number) {
  return del<{ status: string }>(`/api/v2/ai/conversations/${conversationId}`);
}

/** 获取对话消息历史 */
export function getMessages(conversationId: number, signal?: AbortSignal) {
  return get<Message[]>(`/api/v2/ai/conversations/${conversationId}/messages`, undefined, signal);
}

// ============================================================
// SSE 流式对话
// ============================================================

/** 交给 AI 分析的一条告警（只传结构化字段，提示词由后端按 language 拼） */
export interface ChatAlert {
  kind: string;
  namespace: string;
  name: string;
  reason: string;
  message: string;
  timestamp: string;
}

export interface StreamChatParams {
  conversationId: number;
  clusterId: string;
  /** 用户消息；告警分析时不传，改传 alerts */
  message?: string;
  alerts?: ChatAlert[];
  /** 界面语言：后端按它拼告警分析的提示词，回答也用它 */
  language?: string;
}

/**
 * SSE 流式对话
 *
 * 使用原生 fetch + ReadableStream 实现，因为：
 * - Axios 不支持 ReadableStream
 * - EventSource 只支持 GET，无法发送 POST body 和 Auth header
 * 事件分帧与结束判定见 lib/chat-sse。
 *
 * @param params - 请求参数
 * @param onChunk - 收到 text/tool_call/tool_result/notice 时回调
 * @param onDone - 流正常结束回调，接收统计、为什么停、有没有没存上的
 * @param onError - 没有正常结束时回调（原因的文案由调用方按界面语言出）
 * @param signal - AbortSignal，用于取消请求（取消不算错误）
 */
export function streamChat(
  params: StreamChatParams,
  onChunk: (segment: StreamSegment) => void,
  onDone: (done: ChatDone) => void,
  onError: (failure: ChatStreamFailure) => void,
  signal?: AbortSignal,
) {
  // 设备的时区：后端只附在这一次发给模型的消息里，回答里的时间按它写
  const body = JSON.stringify({ ...params, timeZone: deviceTimeZone() });
  const open = (token: string | null) =>
    fetch(`${env.apiUrl}/api/v2/ai/chat`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      body,
      signal,
    });

  session
    .ensure()
    .then(async (token) => {
      let response = await open(token);
      if (response.status === 401 && (await response.clone().json().catch(() => null))?.code === SESSION_EXPIRED_CODE) {
        // 令牌刚好失效：换一次再发（只重发一次；流还没开始，重发不会重复提问）
        const renewed = await session.renew().catch(() => null);
        if (renewed) response = await open(renewed);
      }
      if (!response.ok) {
        onError({ kind: "http", status: response.status });
        return;
      }
      if (!response.body) {
        onError({ kind: "network", message: "ReadableStream unavailable" });
        return;
      }
      const failure = await readChatStream(response.body, { onSegment: onChunk, onDone });
      if (failure) onError(failure);
    })
    .catch((err) => {
      // 用户主动中断，不视为错误
      if (err?.name === "AbortError") return;
      onError({ kind: "network", message: err?.message ?? "" });
    });
}
