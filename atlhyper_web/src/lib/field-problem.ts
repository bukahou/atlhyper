import { isAxiosError } from "axios";

/** 后端判出的某一项不合格（400、409 的 FieldError 带 problem）：页面按 字段 + 原因代码 写成话，规则只在后端 */
export interface FieldProblem {
  field: string;
  problem: string;
  params: Record<string, unknown>;
}

/** 不是这种错误时返回 null */
export function fieldProblemOf(error: unknown): FieldProblem | null {
  if (!isAxiosError(error) || (error.response?.status !== 400 && error.response?.status !== 409)) return null;
  const body = error.response.data as { field?: unknown; problem?: unknown; params?: unknown } | undefined;
  if (typeof body?.field !== "string" || typeof body.problem !== "string") return null;
  const params = body.params !== null && typeof body.params === "object" ? (body.params as Record<string, unknown>) : {};
  return { field: body.field, problem: body.problem, params };
}
