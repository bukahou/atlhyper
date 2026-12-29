/**
 * Axios 请求封装
 *
 * 适配 Master V2 API
 *
 * 登录：
 * - 发请求前从 api/session 取访问令牌（只在内存里；快到期时先换，几个请求共用一次）
 * - 回 401 且 code = session_expired（令牌失效）：强制换一次，换到了把这个请求重发一次；换不到由 api/session 回到访客并提示
 * - 判断只看状态码与 code，⛔ 不看报错文字
 *
 * 响应格式（Master V2）：
 * - 成功: HTTP 200，直接返回 JSON 数据
 * - 错误: HTTP 4xx/5xx，返回 { error: "错误信息", code?: "原因代码" }
 */

import axios, { type AxiosInstance, type AxiosResponse, type InternalAxiosRequestConfig, type AxiosError } from "axios";
import { env } from "@/config/env";
import { connection } from "./connection";
import { isUnreachable } from "@/lib/connection";
import { session, SESSION_EXPIRED_CODE } from "./session";

// ============================================================
// 失败的请求要不要上报（记日志）
// ============================================================

/**
 * 请求失败后要不要上报。
 *
 * 数据层在查询参数变化、组件卸载时会主动取消还没返回的请求 —— 这是正常行为，
 * 不该在控制台留下一条 error。
 */
export function shouldReportRequestFailure(error: unknown): boolean {
  if (axios.isCancel(error)) return false;
  return (error as { code?: unknown } | null | undefined)?.code !== "ERR_CANCELED";
}

// ============================================================
// Axios 实例配置
// ============================================================
/** 等多久没有回应就放弃。要比主控等 Agent 的上限（30 秒）长：让主控先说清是等谁超时了，不是页面先断开 */
const REQUEST_TIMEOUT_MS = 40_000;

const request: AxiosInstance = axios.create({
  baseURL: env.apiUrl,
  timeout: REQUEST_TIMEOUT_MS,
  headers: {
    "Content-Type": "application/json",
  },
});

/** 这个请求已因登录过期重发过一次（不再重发） */
type RetriableConfig = InternalAxiosRequestConfig & { sessionRetried?: boolean };

// 请求拦截器：带上访问令牌（没登录不带；暂时换不了令牌时这次请求报错，不当成访客发出去）
request.interceptors.request.use(async (config: InternalAxiosRequestConfig) => {
  if (typeof window !== "undefined") {
    const token = await session.ensure();
    if (token && config.headers) {
      config.headers["Authorization"] = `Bearer ${token}`;
    }
  }
  return config;
});

// 响应拦截器
// Master V2 使用 HTTP 状态码判断成功/失败，不再使用 code: 20000
request.interceptors.response.use(
  (response: AxiosResponse) => {
    // HTTP 2xx 都视为成功，直接返回
    connection.reportOk();
    return response;
  },
  async (error: AxiosError<{ error?: string; message?: string; code?: string }>) => {
    // 被取消的请求不是失败：不记日志，照样 reject 交给调用方（TanStack Query）处理
    if (!shouldReportRequestFailure(error)) return Promise.reject(error);

    if (isUnreachable(error)) connection.reportLost();
    else connection.reportOk();

    const status = error.response?.status;
    const errorMsg = error.response?.data?.error || error.response?.data?.message || error.message;
    const config = error.config as RetriableConfig | undefined;

    // 令牌失效：换一次再重发这个请求（只重发一次）
    if (status === 401 && error.response?.data?.code === SESSION_EXPIRED_CODE && config && !config.sessionRetried) {
      config.sessionRetried = true;
      const token = await session.recover().catch(() => null);
      if (token) return request(config);
    }

    if (status === 401 || status === 403) {
      console.warn(`[Auth] ${status}:`, errorMsg);
    } else if (status === 404) {
      // 资源不存在或数据未就绪，属正常状态，不打 error
      console.debug("[Request] 404:", errorMsg);
    } else {
      console.error("[Request] Error:", status, errorMsg);
    }

    return Promise.reject(error);
  }
);

export default request;

// ============================================================
// 便捷方法
// ============================================================

/**
 * GET 请求
 */
export const get = <T>(url: string, params?: object, signal?: AbortSignal): Promise<AxiosResponse<T>> => {
  return request.get(url, { params, signal });
};

/**
 * POST 请求
 */
export const post = <T>(url: string, data?: object, signal?: AbortSignal, timeoutMs?: number): Promise<AxiosResponse<T>> => {
  return request.post(url, data, timeoutMs ? { signal, timeout: timeoutMs } : { signal });
};

/**
 * PUT 请求
 */
export const put = <T>(url: string, data?: object): Promise<AxiosResponse<T>> => {
  return request.put(url, data);
};

/**
 * DELETE 请求
 */
export const del = <T>(url: string, params?: object): Promise<AxiosResponse<T>> => {
  return request.delete(url, { params });
};
