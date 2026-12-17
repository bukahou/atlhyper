/**
 * 按需剖析（S3）：能抓的 Pod、抓一次、列表、一次的内容。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

export type Profile = components["schemas"]["Profile"];
export type ProfileSummary = components["schemas"]["ProfileSummary"];
export type ProfileList = components["schemas"]["ProfileList"];
export type ProfileTargets = components["schemas"]["ProfileTargets"];
export type ProfileKind = components["schemas"]["ProfileKind"];
export type ProfileCaptureRequest = components["schemas"]["ProfileCaptureRequest"];

export interface ProfileService {
  clusterId: string;
  namespace: string;
  service: string;
  /** 页面选的环境（空串 = 未标环境）；不带 = 不分环境（后端按环境列时，加环境之前抓的也列出） */
  env?: string;
}

const params = (s: ProfileService) => ({ cluster_id: s.clusterId, namespace: s.namespace, service: s.service, ...(s.env !== undefined ? { env: s.env } : {}) });

export async function getProfileTargets(s: ProfileService, signal?: AbortSignal): Promise<ProfileTargets> {
  return (await get<ProfileTargets>("/api/v2/profiles/targets", params(s), signal)).data;
}

export async function listProfiles(s: ProfileService, signal?: AbortSignal): Promise<ProfileList> {
  return (await get<ProfileList>("/api/v2/profiles", params(s), signal)).data;
}

export async function getProfile(id: string, signal?: AbortSignal): Promise<Profile> {
  return (await get<Profile>(`/api/v2/profiles/${encodeURIComponent(id)}`, undefined, signal)).data;
}

// 抓取是同步的（CPU 最长 30 秒 + 后端余量）：前端等得比网关的写超时（60 秒）久，超时由后端判，前端不先断开
const CAPTURE_TIMEOUT_MS = 70_000;

export async function captureProfile(req: ProfileCaptureRequest): Promise<Profile> {
  return (await post<Profile>("/api/v2/profiles", req, undefined, CAPTURE_TIMEOUT_MS)).data;
}
