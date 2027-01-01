import { paths } from "@/lib/paths";

/** 上层对象能打开的页面：节点（静态 Pod 的上层）到节点页，有清单的到资源页的抽屉，别的（自定义资源、单独的 ReplicaSet）没有页面 */
export function ownerHref(owner: { kind: string; namespace: string; name: string }, listed: Record<string, string>): string | null {
  if (owner.kind === "node") return paths.node(owner.name);
  return Object.hasOwn(listed, owner.kind) ? paths.resources(owner.kind, { namespace: owner.namespace, name: owner.name }) : null;
}
