// 观测查询的条件（链路、日志）：查询工厂、缓存键与取数函数共用

import type { TimeRangeParams } from "@/lib/time-range";
import type { components, operations } from "@/types/api.gen";
import type { CorrelationMode } from "@/types/model/apm";

/** 链路列表的筛选条件 */
export interface TraceFilter {
  service?: string;
  /** 与 service 一起用：只要这个命名空间里的（两个命名空间里同名的服务分开） */
  namespace?: string;
  /** 与 service 一起用：只要这个环境的；空串 = 未标环境，不给 = 全部环境 */
  env?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
  operation?: string;
  minDurationMs?: number;
  limit?: number;
  /** HTTP 状态码（按状态码钻取时用） */
  statusCode?: string;
  /** HTTP 方法（按状态码钻取时用） */
  method?: string;
  /** 排序：不给按时间倒序；duration_desc 按耗时倒序（后端按允许名单核对） */
  sort?: "duration_desc";
}

/** 接口清单按哪一列排（大的在前）；空串 = 一共占了多少时间 */
export type OperationSort = "" | NonNullable<NonNullable<operations["listTraceOperations"]["parameters"]["query"]>["sort"]>;

/** 点开的是哪个接口：清单那一行 */
export type OperationSubject = Pick<components["schemas"]["TraceOperation"], "service" | "namespace" | "environment" | "name">;

/** 一段耗时（毫秒）：不短于 fromMs、比 toMs 短 */
export interface DurationSlice {
  fromMs: number;
  toMs: number;
}

/** 相关性分析的对象：哪个服务（可选到某个操作）、分析失败还是延迟 */
export interface CorrelationSubject {
  serviceName: string;
  /** 只看这个命名空间 / 环境的（env 空串 = 未标环境）；不给 = 不分 */
  namespace?: string;
  env?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
  correlationMode: CorrelationMode;
  operation?: string;
}

/** 日志的筛选条件 + 时间范围（直方图与列表共用的部分） */
export interface LogHistogramParams extends TimeRangeParams {
  search?: string;
  services?: string[];
  /** 服务所在的命名空间（只接受一个） */
  namespace?: string;
  /** 只要这个环境的（空串 = 未标环境）；不给 = 全部环境 */
  env?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
  severities?: string[];
  scopes?: string[];
  /** 只看哪一种来源：app = 应用自己报的，container = 容器输出（没有服务名的）；不给 = 都要 */
  kind?: "app" | "container";
}

/** 日志列表的查询条件：在筛选条件之上再加分页与跨信号关联 */
export interface LogQueryParams extends LogHistogramParams {
  limit?: number;
  offset?: number;
  /** 跨信号关联：按 TraceId 过滤 */
  traceId?: string;
  /** 跨信号关联：按 SpanId 过滤 */
  spanId?: string;
}
