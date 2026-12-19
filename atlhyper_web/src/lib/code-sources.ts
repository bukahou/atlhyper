/**
 * 设置 · 代码来源的纯函数：已加载数据的即时筛选、登记对话框里选中的服务 → 请求的各项。
 * 规则（认不认、合不合格）只在后端；这里不校验仓库写法。
 */
import type { CodeRegistrationItem, ServiceCodeSource } from "@/api/code";

/** 一个服务（命名空间，服务名，环境）的键 */
export const serviceKey = (s: { namespace: string; service: string; environment: string }) => `${s.namespace}\u0000${s.service}\u0000${s.environment}`;

/** 搜索（服务名、命名空间、仓库，不分大小写）与「只看缺的」 */
export function filterSources(rows: ServiceCodeSource[], query: string, onlyMissing: boolean): ServiceCodeSource[] {
  const q = query.trim().toLowerCase();
  return rows.filter((r) => {
    if (onlyMissing && r.state === "found") return false;
    if (!q) return true;
    return [r.namespace, r.service, r.environment, r.repo, r.repoUrl].some((v) => v.toLowerCase().includes(q));
  });
}

/** 登记的环境：各环境都算（null），或只对每个选中服务自己的那个环境 */
export type RegistrationEnvMode = "all" | "each";

/** 选中的服务 → 登记的各项（同一个服务名在几个环境都选了、又按「各环境都算」时只留一项） */
export function registrationItems(selected: ServiceCodeSource[], repo: string, subdir: string, mode: RegistrationEnvMode): CodeRegistrationItem[] {
  const seen = new Set<string>();
  const out: CodeRegistrationItem[] = [];
  for (const s of selected) {
    const environment = mode === "all" ? null : s.environment;
    const k = `${s.namespace}\u0000${s.service}\u0000${environment ?? "\u0001"}`;
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ namespace: s.namespace, service: s.service, environment, repo: repo.trim(), subdir: subdir.trim() });
  }
  return out;
}
