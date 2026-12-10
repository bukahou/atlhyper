/**
 * 演示数据按审计页的筛选条件取一页（与后端同样的筛选项：结果、种类、起点、分页）。
 * 每条虚构记录属于哪一种直接标在这里，不在前端另写一份「动作 → 种类」的规则。
 */
import type { AuditLogItem } from "@/types/auth";
import type { AuditPageFilter } from "@/queries/keys";
import { MOCK_AUDIT_LOGS } from "./data";

const MOCK_KIND: Record<number, AuditPageFilter["kind"]> = { 2: "operation", 3: "read", 4: "operation", 5: "operation" };

export function mockAuditPage(filter: AuditPageFilter): { items: AuditLogItem[]; total: number; retentionDays: number } {
  const since = filter.since ? Date.parse(filter.since) : null;
  const matched = MOCK_AUDIT_LOGS.filter(
    (log) =>
      (filter.success === undefined || log.success === filter.success) &&
      (filter.kind === undefined || MOCK_KIND[log.id] === filter.kind) &&
      (since === null || Date.parse(log.timestamp) >= since),
  );
  return { items: matched.slice(filter.offset, filter.offset + filter.limit), total: matched.length, retentionDays: 180 };
}
