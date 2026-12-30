/** 总览上的两张表：应用（GET /api/v2/overview/apps）与机器（GET /api/v2/overview/machines） */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type HomeApps = components["schemas"]["HomeApps"];
export type HomeApp = components["schemas"]["HomeApp"];
export type HomeMachines = components["schemas"]["HomeMachines"];
export type HomeMachine = components["schemas"]["HomeMachine"];

export const getHomeApps = (clusterId: string, signal?: AbortSignal) => get<HomeApps>("/api/v2/overview/apps", { cluster_id: clusterId }, signal);
export const getHomeMachines = (clusterId: string, signal?: AbortSignal) => get<HomeMachines>("/api/v2/overview/machines", { cluster_id: clusterId }, signal);
