// types/observe.ts
// 观测模块跨信号类型（由 api/openapi.yaml 生成）
import type { components } from "./api.gen";

/** 各信号的数据新鲜度。判定在后端完成，前端只渲染文案和颜色 */
export type FreshnessResponse = components["schemas"]["FreshnessResponse"];
export type TelemetryIntake = components["schemas"]["TelemetryIntake"];
/** 指标 / 链路 / 日志 / SLO / K8s */
export type FreshnessSignal = FreshnessResponse["signals"][number]["signal"];
