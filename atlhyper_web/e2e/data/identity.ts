/**
 * 认得出是谁：几种都有的一套数据 —— 同一个应用的正式与开发、没写环境的、只有一个服务的、二十多个服务的、两个应用里短名字相同的。
 * generated/ 里的是主控的代码算出来的（api/query 各子文件夹的 web_fixture_*_test.go 守着），页面照着后端真的会给的样子测。
 */
import type { Handlers, Schemas } from "../support/routes";
import directory from "./generated/directory.json";
import troubledDirectory from "./generated/directory-trouble.json";
import graph from "./generated/map.json";
import troubledGraph from "./generated/map-trouble.json";
import services from "./generated/services.json";
import troubledServices from "./generated/services-trouble.json";
import trace from "./generated/trace.json";
import { ago, lastHour } from "./time";
import { TRACE_ID } from "./telemetry";

const graphOf = (g: unknown): Schemas["ServiceMapView"] => ({ ...(g as Schemas["ServiceMapView"]), window: lastHour });

export const manyApps = {
  "GET /api/v2/observe/services/directory": directory as Schemas["ServiceDirectoryView"],
  "GET /api/v2/observe/services/map": graphOf(graph),
  "GET /api/v2/observe/services": { ...(services as unknown as Schemas["ServiceListView"]), window: lastHour },
} satisfies Handlers;

/** 开发里的 history 出了问题、library 受牵连，正式都正常 */
export const devInTrouble = {
  ...manyApps,
  "GET /api/v2/observe/services/directory": troubledDirectory as Schemas["ServiceDirectoryView"],
  "GET /api/v2/observe/services/map": graphOf(troubledGraph),
  "GET /api/v2/observe/services": { ...(troubledServices as unknown as Schemas["ServiceListView"]), window: lastHour },
} satisfies Handlers;

/** 一条经过七个服务的链路 */
export const browseTrace: Schemas["APMTraceDetailView"] = {
  ...(trace as unknown as Schemas["APMTraceDetailView"]), traceId: TRACE_ID,
  spans: (trace.spans as unknown as Schemas["APMSpan"][]).map((s) => ({ ...s, traceId: TRACE_ID, timestamp: ago(8) })),
};
