/**
 * 关于：各组件的版本与状态（GET /api/v2/about，需要 audit.read）。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type AboutResponse = components["schemas"]["AboutResponse"];
export type AboutComponent = components["schemas"]["AboutComponent"];

export function getAbout(signal?: AbortSignal) {
  return get<AboutResponse>("/api/v2/about", undefined, signal);
}
