/**
 * 后台调查、复盘起草、后台摘要用哪种语言写（全局一项；对话跟提问人的界面语言）。可选项由后端给。
 * 类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, put } from "./request";

export type AIWritingLanguage = components["schemas"]["AIWritingLanguage"];

export async function getWritingLanguage(signal?: AbortSignal): Promise<AIWritingLanguage> {
  return (await get<AIWritingLanguage>("/api/v2/ai/writing-language", undefined, signal)).data;
}

export async function setWritingLanguage(language: string): Promise<AIWritingLanguage> {
  return (await put<AIWritingLanguage>("/api/v2/ai/writing-language", { language })).data;
}
