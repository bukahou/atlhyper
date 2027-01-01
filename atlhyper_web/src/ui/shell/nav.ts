import type { IconName } from "@/ui/primitives/icons";
import { paths } from "@/lib/paths";

export type NavKey = "home" | "incidents" | "changes" | "map" | "services" | "middleware" | "errors" | "aiApps" | "infra" | "workloads" | "capacity" | "logs" | "traces" | "slo";

export interface NavItem {
  key: NavKey;
  icon: IconName;
  href: string;
}

/** 侧栏的一组；第一组没有名字 */
export interface NavGroup {
  key: "" | "apps" | "machines";
  items: NavItem[];
}

/** 侧栏导航：出事了先看的、应用的、机器的（「问 AtlHyper」在它们上面，见 Sidebar） */
export const NAV: NavGroup[] = [
  {
    key: "",
    items: [
      { key: "home", icon: "home", href: paths.home() },
      { key: "incidents", icon: "alert", href: paths.incidents() },
      { key: "changes", icon: "history", href: paths.changes() },
    ],
  },
  {
    key: "apps",
    items: [
      { key: "map", icon: "graph", href: paths.serviceMap() },
      { key: "services", icon: "svc", href: paths.services() },
      { key: "middleware", icon: "database", href: paths.middleware() },
      { key: "traces", icon: "trace", href: paths.traces() },
      { key: "logs", icon: "logs", href: paths.logs() },
      { key: "errors", icon: "err", href: paths.errors() },
      { key: "slo", icon: "gauge", href: paths.slo() },
      { key: "aiApps", icon: "chip", href: paths.aiApps() },
    ],
  },
  {
    key: "machines",
    items: [
      { key: "infra", icon: "server", href: paths.infra() },
      { key: "workloads", icon: "box", href: paths.resources("deployment") },
      { key: "capacity", icon: "disk", href: paths.capacity() },
    ],
  },
];

const under = (pathname: string, base: string) => pathname === base || pathname.startsWith(`${base}/`);

/**
 * 当前页是导航里的哪一项：路径相同或在它下面，几项都算时取写得最细的（/services/map 是「依赖图」，不是「服务」）。
 * 总览只认本页，否则所有页都算在总览下；各种 K8s 资源都算在「工作负载」下
 */
export function currentNav(pathname: string): NavKey | null {
  let best: { key: NavKey; length: number } | null = null;
  for (const { key, href } of NAV.flatMap((g) => g.items)) {
    const base = key === "workloads" ? paths.resourcesRoot() : href.split("?")[0];
    const hit = base === "/" ? pathname === "/" : under(pathname, base);
    if (hit && (!best || base.length > best.length)) best = { key, length: base.length };
  }
  return best?.key ?? null;
}

/** 这一页全靠遥测（链路、日志、入口指标），没有装时整页没东西可看。总览、基础设施等页还有别的内容，不算 */
export function needsTelemetry(pathname: string): boolean {
  return [paths.services(), paths.errors(), paths.aiApps(), paths.logs(), paths.traces(), paths.slo()].some((base) => under(pathname, base));
}

/** 这一页一直列全部环境：事件与总览不能因为选了一个环境就看不到别处出的事 */
export function listsEveryEnv(pathname: string): boolean {
  return pathname === paths.home() || under(pathname, paths.incidents()) || under(pathname, paths.changes());
}

/** 这一页按集群取数，没有集群时整页没东西可看。设置、我的账号、设计规范不按集群；单独一起事件、一次对话按编号取，集群不在了也看得到 */
export function needsCluster(pathname: string): boolean {
  if ([paths.settingsRoot(), paths.account(), paths.kit()].some((base) => under(pathname, base))) return false;
  return ![paths.incidents(), paths.ask()].some((list) => pathname.startsWith(`${list}/`));
}
