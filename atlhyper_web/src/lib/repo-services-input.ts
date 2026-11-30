/**
 * 仓库对应的服务：以「命名空间/名称」编辑（纯函数）。格式与后端一致（DNS-1123 标签、最多 50 个、去重），后端仍是裁决方。
 */
import type { RepoServiceRef } from "@/api/github";

export const REPO_SERVICES_MAX = 50;
const LABEL = "[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?";
const SERVICE_REF = new RegExp(`^${LABEL}/${LABEL}$`);

export const serviceRefText = (ref: RepoServiceRef) => `${ref.namespace}/${ref.name}`;

/** 一项「命名空间/名称」是否合规 */
export function isServiceRefText(text: string): boolean {
  return SERVICE_REF.test(text);
}

/** 文本 → 请求体；保留顺序、去重 */
export function serviceRefsFromTexts(texts: string[]): RepoServiceRef[] {
  const seen = new Set<string>();
  const refs: RepoServiceRef[] = [];
  for (const text of texts) {
    if (seen.has(text)) continue;
    seen.add(text);
    const [namespace, name] = text.split("/");
    refs.push({ namespace, name });
  }
  return refs;
}

export type RepoServicesProblem = "invalid" | "tooMany";

export function repoServicesProblem(texts: string[]): RepoServicesProblem | null {
  if (texts.some((t) => !isServiceRefText(t))) return "invalid";
  if (new Set(texts).size > REPO_SERVICES_MAX) return "tooMany";
  return null;
}
