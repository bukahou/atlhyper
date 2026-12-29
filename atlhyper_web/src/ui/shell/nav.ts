import type { IconName } from "@/ui/primitives/icons";
import { paths } from "@/ui/paths";

export type NavKey = "home" | "incidents" | "changes" | "services" | "errors" | "aiApps" | "infra" | "logs" | "traces" | "slo";

export interface NavItem {
  key: NavKey;
  icon: IconName;
  /** null = 这一页还没做（导航里显示「开发中」） */
  href: string | null;
}

/** 侧栏导航，顺序与设计稿一致 */
export const NAV: NavItem[] = [
  { key: "home", icon: "home", href: paths.home() },
  { key: "incidents", icon: "alert", href: paths.incidents() },
  { key: "changes", icon: "history", href: paths.changes() },
  { key: "services", icon: "svc", href: paths.services() },
  { key: "errors", icon: "err", href: paths.errors() },
  { key: "aiApps", icon: "chip", href: paths.aiApps() },
  { key: "infra", icon: "server", href: paths.infra() },
  { key: "logs", icon: "logs", href: paths.logs() },
  { key: "traces", icon: "trace", href: paths.traces() },
  { key: "slo", icon: "gauge", href: paths.slo() },
];

/** 当前页属于导航的这一项：路径相同或在它下面（总览只认本页，否则所有页都算在总览下） */
export function isCurrent(pathname: string, href: string): boolean {
  const base = href.split("?")[0];
  if (base === "/") return pathname === "/";
  return pathname === base || pathname.startsWith(`${base}/`);
}

/** 这一页全靠遥测（链路、日志、入口指标），没有装时整页没东西可看。总览、基础设施等页还有别的内容，不算 */
export function needsTelemetry(pathname: string): boolean {
  return [paths.services(), paths.errors(), paths.aiApps(), paths.logs(), paths.traces(), paths.slo()].some((base) => pathname === base || pathname.startsWith(`${base}/`));
}

/** 这一页按集群取数，没有集群时整页没东西可看。设置、我的账号、设计规范不按集群；单独一起事件、一次对话按编号取，集群不在了也看得到 */
export function needsCluster(pathname: string): boolean {
  if ([paths.settingsRoot(), paths.account(), paths.kit()].some((base) => pathname === base || pathname.startsWith(`${base}/`))) return false;
  return ![paths.incidents(), paths.ask()].some((list) => pathname.startsWith(`${list}/`));
}
