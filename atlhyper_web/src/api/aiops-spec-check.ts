/**
 * 编译期核对：规格（api/openapi.yaml）生成的事件类型能当手写类型用 —— 后端改了字段而这边没跟上时类型检查不过。
 * 手写类型还在用（各组件按它们拆分组合），逐步换成生成的；在那之前由这里保证两边不走样。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { Incident, IncidentDetail, IncidentStats } from "./aiops";

type Schemas = components["schemas"];

export const incidentFromSpec = (x: Schemas["AIOpsIncident"]): Incident => x;
export const incidentDetailFromSpec = (x: Schemas["AIOpsIncidentDetail"]): IncidentDetail => x;
export const incidentStatsFromSpec = (x: Schemas["AIOpsIncidentStats"]): IncidentStats => x;
