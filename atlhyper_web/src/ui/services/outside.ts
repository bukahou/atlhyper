/**
 * 跑在外面的机器上的服务：命名空间的写法与主控的 machine.OutsideNamespace 同一个规则（Go 一侧有测试核对这个常量），
 * 这里只管怎么写给人看；是不是外面的、在哪几台机器上，后端在服务的 outside 里给。
 */
import { fill } from "@/lib/format/template";

export const OUTSIDE_NAMESPACE = "_outside";

/** 跑在外面的机器上的服务的命名空间 */
export const isOutside = (namespace: string): boolean => namespace === OUTSIDE_NAMESPACE || namespace.startsWith(`${OUTSIDE_NAMESPACE}.`);

interface OutsideTexts {
  outside: { namespace: string; namespaceOf: string };
}

/** 命名空间写给人看：外面的写成「外面的机器」，应用自己写了 service.namespace 的带上它；其余原样 */
export function namespaceText(namespace: string, s: OutsideTexts): string {
  if (namespace === OUTSIDE_NAMESPACE) return s.outside.namespace;
  if (isOutside(namespace)) return fill(s.outside.namespaceOf, { namespace: namespace.slice(OUTSIDE_NAMESPACE.length + 1) });
  return namespace;
}
