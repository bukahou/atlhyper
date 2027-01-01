/**
 * Gateway 一类的写法：监听写成「协议 端口 · 允许的域名」；HTTPRoute 挂在的 Gateway（namespace/name）换成抽屉要的对象。
 */
import type { GatewayItem } from "@/api/scaling-routing";
import type { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { fill } from "@/lib/format/template";

type Texts = Pick<typeof resourcesZh, "gatewayListener" | "gatewayAnyHost">;

export function gatewayListenerText(l: GatewayItem["listeners"][number], s: Texts): string {
  return fill(s.gatewayListener, { protocol: l.protocol, port: l.port, host: l.hostname || s.gatewayAnyHost });
}

/** "namespace/name" → { namespace, name }；不是这种写法时为 null */
export function parentRef(parent: string): { namespace: string; name: string } | null {
  const i = parent.indexOf("/");
  if (i <= 0 || i === parent.length - 1) return null;
  return { namespace: parent.slice(0, i), name: parent.slice(i + 1) };
}
