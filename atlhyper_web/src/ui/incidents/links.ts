/**
 * 事件成员 → 新界面里能打开它的页面（Pod / Service / Ingress 到资源页的抽屉，节点到节点页）；其余类型没有页面。
 */
import { paths } from "@/ui/paths";

export function memberHref(type: string, namespace: string, name: string): string | null {
  switch (type) {
    case "pod":
    case "service":
    case "ingress":
      return namespace ? paths.resources(type, { namespace, name }) : null;
    case "node":
      return paths.node(name);
  }
  return null;
}
