/**
 * 不在 K8s 里的机器（看要 metrics.read；登记、改、换令牌、吊销要 clusters.manage）
 */
import type { components } from "@/types/api.gen";
import { withFields } from "@/lib/unreadable";
import type { NicDropMark } from "./node-metrics";
import type { Point } from "@/types/node-metrics";
import { del, get, post, put } from "./request";

export type Machine = components["schemas"]["MachineView"];
export type MachineList = components["schemas"]["MachineList"];
export type MachineDetail = components["schemas"]["MachineDetail"];
export type MachineCollect = components["schemas"]["MachineCollect"];
export type MachineRead = components["schemas"]["MachineRead"];
export type MachineLacks = components["schemas"]["MachineLacks"];
/** 因为是什么系统而没有的一样：收不了的，或没有的读数 */
export type MachineLack = (MachineLacks["collect"] | MachineLacks["measures"])[number];
export type MachineScript = components["schemas"]["MachineScript"];
export type MachineContainer = components["schemas"]["MachineContainer"];
export type MachineLogQuery = components["schemas"]["MachineLogQuery"];
export type MachineLogPage = components["schemas"]["MachineLogPage"];
/** 一台节点或机器上谁在用（两种同一个样子） */
export type MachinePrograms = components["schemas"]["MachinePrograms"];
/** 看哪一段：最近几小时，或写明的起止 */
export type ProgramsSpan = { hours: number } | { start: string; end: string };
export type MachineLogEntry = components["schemas"]["MachineLogEntry"];
export type MachineItemQuietInput = components["schemas"]["MachineItemQuietInput"];export type MachineUpdateInput = components["schemas"]["MachineUpdateInput"];
export type MachineAddInput = components["schemas"]["MachineAddInput"];

/**
 * 登记一台、换一枚令牌的结果。token 是明文，只在这一次响应里。
 * ⛔ 不写进查询缓存、localStorage 或日志。
 */
export type MachineIssued = components["schemas"]["MachineIssued"];

/** 与节点的历史同一个样子 */
export interface MachineHistory {
  series: Record<string, Point[]>;
  nicDrops: NicDropMark[];
}

const machinePath = (id: string) => `/api/v2/machines/${encodeURIComponent(id)}`;

/** GET /api/v2/machines */
export function getMachines(clusterId: string, signal?: AbortSignal) {
  return get<MachineList>("/api/v2/machines", { cluster_id: clusterId }, signal);
}

/** GET /api/v2/machines/{id} */
export function getMachine(id: string, signal?: AbortSignal) {
  return get<MachineDetail>(machinePath(id), undefined, signal);
}

/** GET /api/v2/machines/{id}/history */
export async function getMachineHistory(id: string, hours: number, signal?: AbortSignal): Promise<MachineHistory> {
  const { data } = await get<{ data: Record<string, Point[]> | null; nicDrops: NicDropMark[] | null }>(`${machinePath(id)}/history`, { hours }, signal);
  const got = withFields(data, "data");
  return { series: got.data ?? {}, nicDrops: got.nicDrops ?? [] };
}

/** GET /api/v2/machines/{id}/programs（要 programs.read） */
export function getMachinePrograms(id: string, span: ProgramsSpan, signal?: AbortSignal) {
  return get<MachinePrograms>(`${machinePath(id)}/programs`, span, signal);
}

/** GET /api/v2/node-metrics/{name}/programs（要 programs.read） */
export function getNodePrograms(clusterId: string, nodeName: string, span: ProgramsSpan, signal?: AbortSignal) {
  return get<MachinePrograms>(`/api/v2/node-metrics/${encodeURIComponent(nodeName)}/programs`, { cluster_id: clusterId, ...span }, signal);
}

/** POST /api/v2/machines/{id}/logs/query */
export function queryMachineLogs(id: string, query: MachineLogQuery, signal?: AbortSignal) {
  return post<MachineLogPage>(`${machinePath(id)}/logs/query`, query, signal);
}

/** POST /api/v2/machines（名字不行时 400，带 problem） */
export function addMachine(input: MachineAddInput) {
  return post<MachineIssued>("/api/v2/machines", input);
}

/** PUT /api/v2/machines/{id}：一次改一样（收什么写得不对时 400，带 problem） */
export function updateMachine(id: string, change: MachineUpdateInput) {
  return put<void>(machinePath(id), change);
}

/** POST /api/v2/machines/{id}/token：旧的当场作废 */
export function rotateMachineToken(id: string) {
  return post<MachineIssued>(`${machinePath(id)}/token`);
}

/** DELETE /api/v2/machines/{id} */
export function removeMachine(id: string) {
  return del<void>(machinePath(id));
}

/** POST /api/v2/machines/{id}/program/update：叫它换成主控带着的那一版（现在不能换时 409，code = cannot_update） */
export function updateMachineProgram(id: string) {
  return post<void>(`${machinePath(id)}/program/update`);
}

/** POST /api/v2/machines/programs/update：这个集群里能换的全部，一台成了再换下一台 */
export function updateAllMachinePrograms(clusterId: string) {
  return post<{ queued: number }>("/api/v2/machines/programs/update", { clusterId });
}

/** PUT /api/v2/machines/programs/auto-update：主控升级之后，机器自己一台一台换 */
export function setMachineAutoUpdate(clusterId: string, enabled: boolean) {
  return put<void>("/api/v2/machines/programs/auto-update", { clusterId, enabled });
}

/** PUT /api/v2/machines/{id}/items/quiet：上面的一个脚本、一个容器不提醒，或重新提醒 */
export function setMachineItemQuiet(id: string, item: MachineItemQuietInput) {
  return put<void>(`${machinePath(id)}/items/quiet`, item);
}
