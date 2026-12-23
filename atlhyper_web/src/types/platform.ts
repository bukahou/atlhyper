/** 集群底层（GET /api/v2/observe/platform）：形状取自 API 规格 */
import type { components } from "./api.gen";

export type PlatformHealth = components["schemas"]["PlatformHealth"];
export type PlatformRow = components["schemas"]["PlatformRow"];
export type PlatformPhrase = components["schemas"]["PlatformPhrase"];
export type PlatformCode = components["schemas"]["PlatformCode"];
export type PlatformRowKey = PlatformRow["key"];
