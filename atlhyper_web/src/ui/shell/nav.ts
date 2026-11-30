import type { IconName } from "@/ui/primitives/icons";
import { paths } from "@/ui/paths";

export type NavKey = "home" | "incidents" | "services" | "errors" | "aiApps" | "infra" | "logs" | "traces" | "slo";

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
  { key: "services", icon: "svc", href: paths.services() },
  { key: "errors", icon: "err", href: paths.errors() },
  { key: "aiApps", icon: "chip", href: paths.aiApps() },
  { key: "infra", icon: "server", href: paths.infra() },
  { key: "logs", icon: "logs", href: paths.logs() },
  { key: "traces", icon: "trace", href: paths.traces() },
  { key: "slo", icon: "gauge", href: paths.slo() },
];
