/**
 * 仓库对应的服务：以「命名空间/名称」编辑，每项可只对一个环境（纯函数）。格式与后端一致（DNS-1123 标签、最多 50 个、去重），
 * 最终以后端校验为准。
 */
import type { RepoServiceRef } from "@/api/github";

export const REPO_SERVICES_MAX = 50;
const LABEL = "[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?";
const SERVICE_REF = new RegExp(`^${LABEL}/${LABEL}$`);

export const serviceRefText = (ref: RepoServiceRef) => `${ref.namespace}/${ref.name}`;

/** 编辑中的一项：「命名空间/名称」与环境（null = 各环境都算，空串 = 只对未标环境的） */
export interface RepoServiceRow {
  text: string;
  env: string | null;
}

/** 一项「命名空间/名称」是否合规 */
export function isServiceRefText(text: string): boolean {
  return SERVICE_REF.test(text);
}

/** 已登记的 → 编辑中的（环境原样带上，保存时不丢） */
export function rowsFromRefs(refs: RepoServiceRef[]): RepoServiceRow[] {
  return refs.map((r) => ({ text: serviceRefText(r), env: r.environment ?? null }));
}

const rowKey = (r: RepoServiceRow) => `${r.text}\u0000${r.env === null ? "*" : `=${r.env}`}`;

/** 同一个服务、同一个环境（各环境都算算一种）已经有了 */
export function hasRow(rows: RepoServiceRow[], row: RepoServiceRow): boolean {
  return rows.some((r) => rowKey(r) === rowKey(row));
}

/** 编辑中的 → 请求体；保留顺序、去重；不带环境的不传 environment（各环境都算） */
export function serviceRefsFromRows(rows: RepoServiceRow[]): RepoServiceRef[] {
  const seen = new Set<string>();
  const refs: RepoServiceRef[] = [];
  for (const row of rows) {
    const key = rowKey(row);
    if (seen.has(key)) continue;
    seen.add(key);
    const [namespace, name] = row.text.split("/");
    refs.push(row.env === null ? { namespace, name } : { namespace, name, environment: row.env });
  }
  return refs;
}

type RepoServicesProblem = "invalid" | "tooMany";

export function repoServicesProblem(rows: RepoServiceRow[]): RepoServicesProblem | null {
  if (rows.some((r) => !isServiceRefText(r.text))) return "invalid";
  if (new Set(rows.map(rowKey)).size > REPO_SERVICES_MAX) return "tooMany";
  return null;
}
