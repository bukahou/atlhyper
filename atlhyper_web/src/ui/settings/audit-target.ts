/**
 * 审计「对象」一栏：只记了编号的告警条件、事件，后端给了名字时写名字（事件写主体），编号放在后面；其余照记下的写。
 */
import type { AuditLogItem } from "@/types/auth";

export function auditTargetText(
  target: NonNullable<AuditLogItem["target"]>,
  named: AuditLogItem["targetName"],
  subjectTypes: Record<string, string>,
): { main: string; id: string | null } {
  if (named) {
    if (named.subjectType === "logs") return { main: subjectTypes.logs, id: target.name }; // 没有自己的名字
    const type = named.subjectType ? `${subjectTypes[named.subjectType] ?? named.subjectType} ` : "";
    return { main: `${type}${named.name}`, id: target.name };
  }
  return { main: target.namespace ? `${target.namespace} / ${target.name}` : target.name, id: null };
}
