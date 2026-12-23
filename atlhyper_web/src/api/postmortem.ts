/**
 * 复盘（A4）：读、改正文与后续事项、（重新）起草、确认、标不需要。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, post, put } from "./request";

export type Postmortem = components["schemas"]["Postmortem"];
export type PostmortemUpdate = components["schemas"]["PostmortemUpdate"];
export type PostmortemActionItem = components["schemas"]["PostmortemActionItem"];
export type PostmortemSections = components["schemas"]["PostmortemSections"];

const base = (id: string) => `/api/v2/aiops/incidents/${encodeURIComponent(id)}/postmortem`;

export async function getPostmortem(id: string, signal?: AbortSignal): Promise<Postmortem> {
  return (await get<Postmortem>(base(id), undefined, signal)).data;
}

export async function updatePostmortem(id: string, update: PostmortemUpdate): Promise<Postmortem> {
  return (await put<Postmortem>(base(id), update)).data;
}

export type PostmortemAction = "draft" | "confirm" | "skip";

/** replaceEdited：现在的稿有人改过时，确认用新稿换掉（只对起草有用） */
export async function postmortemAction(id: string, action: PostmortemAction, replaceEdited = false): Promise<Postmortem> {
  return (await post<Postmortem>(`${base(id)}/${action}`, replaceEdited ? { replaceEdited } : {})).data;
}
