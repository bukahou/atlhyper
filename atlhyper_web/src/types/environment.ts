/** 环境体检（GET /api/v2/environment…）：形状取自 API 规格 */
import type { components } from "./api.gen";

export type EnvironmentCheck = components["schemas"]["EnvironmentCheck"];
export type EnvironmentItem = components["schemas"]["EnvironmentItem"];
export type EnvironmentRow = components["schemas"]["EnvironmentRow"];
export type EnvironmentHow = components["schemas"]["EnvironmentHow"];
export type EnvironmentPhrase = components["schemas"]["EnvironmentPhrase"];
export type EnvironmentCode = components["schemas"]["EnvironmentCode"];
export type EnvironmentKey = components["schemas"]["EnvironmentKey"];
export type EnvironmentBrief = components["schemas"]["EnvironmentBrief"];
export type EnvironmentCluster = components["schemas"]["EnvironmentCluster"];
export type EnvironmentLink = Exclude<EnvironmentHow["link"], "">;
export type EnvironmentPage = keyof EnvironmentBrief["reasons"];
