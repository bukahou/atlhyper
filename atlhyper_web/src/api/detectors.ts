/**
 * 系统自带的检测（A5）：和平时比、容器出问题、Agent 失联 —— 开没开与怎么判（参数只读）。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, put } from "./request";

export type Detector = components["schemas"]["Detector"];
export type DetectorKey = components["schemas"]["DetectorKey"];
export type DetectorList = components["schemas"]["DetectorList"];
export type DetectorReason = NonNullable<components["schemas"]["DetectorParams"]["reasons"]>[number];

export async function listDetectors(signal?: AbortSignal): Promise<DetectorList> {
  return (await get<DetectorList>("/api/v2/notify/detectors", undefined, signal)).data;
}

export async function setDetector(key: DetectorKey, enabled: boolean): Promise<Detector> {
  return (await put<Detector>(`/api/v2/notify/detectors/${encodeURIComponent(key)}`, { enabled })).data;
}
