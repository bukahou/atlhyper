/** 服务清单上的即时筛选：数据已经在手里，只挑要显示的行（分块、先后、合计由后端给，不因为筛了就变） */
import type { ServiceApp, ServiceRow } from "@/api/observe-services";

export interface ServiceFilter {
  /** 搜的字：服务名、命名空间、应用名里有它；几个词用空格隔开，都要有 */
  text: string;
  /** 只看哪个命名空间；空串 = 全部 */
  namespace: string;
}

export const isFiltering = (f: ServiceFilter): boolean => f.text.trim() !== "" || f.namespace !== "";

function matches(r: ServiceRow, app: string, f: ServiceFilter): boolean {
  if (f.namespace && r.namespace !== f.namespace) return false;
  const words = f.text.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const name = [app, r.namespace, r.name, r.environment, ...r.alsoServices].join(" ").toLowerCase();
  return words.every((w) => name.includes(w));
}

/** 筛完一行都不剩的块不出现 */
export function shownApps(apps: ServiceApp[], f: ServiceFilter): ServiceApp[] {
  if (!isFiltering(f)) return apps;
  return apps.map((a) => ({ ...a, services: a.services.filter((r) => matches(r, a.app, f)) })).filter((a) => a.services.length > 0);
}

export const shownUntraced = (rows: ServiceRow[], f: ServiceFilter): ServiceRow[] => (isFiltering(f) ? rows.filter((r) => matches(r, "", f)) : rows);
