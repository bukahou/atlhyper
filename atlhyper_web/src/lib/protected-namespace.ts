/**
 * 白名单里写了、但不会生效的命名空间（系统的与 AtlHyper 自己的）。名单由后端给，以 * 结尾的按前缀认；
 * 这里只用来在填写时提示，真正拦下的是后端执行前的核对。
 */
export function inertNamespaces(namespaces: readonly string[], protectedList: readonly string[]): string[] {
  return namespaces.filter((ns) => protectedList.some((p) => (p.endsWith("*") ? ns.startsWith(p.slice(0, -1)) : ns === p)));
}
