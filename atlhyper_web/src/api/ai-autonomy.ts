/**
 * AtlHyper 能做到哪一步（A2）：0 只看 / 1 调查 / 2 批准后动手 / 3 白名单里的自己动手，以及「限制」卡片的几项。
 * 类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, put } from "./request";

export type AIAutonomy = components["schemas"]["AIAutonomy"];
export type AutonomyRule = components["schemas"]["AutonomyRule"];
export type AutonomyUpdate = components["schemas"]["AutonomyUpdate"];

export async function getAutonomy(signal?: AbortSignal): Promise<AIAutonomy> {
  return (await get<AIAutonomy>("/api/v2/ai/autonomy", undefined, signal)).data;
}

export async function setAutonomy(update: AutonomyUpdate): Promise<AIAutonomy> {
  return (await put<AIAutonomy>("/api/v2/ai/autonomy", update)).data;
}
