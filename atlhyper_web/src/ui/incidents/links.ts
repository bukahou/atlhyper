/**
 * 事件成员 → 新界面里能打开它的页面：入口有域名时到域名详情（SLO），否则 Pod / Service / Ingress 到资源页的抽屉，
 * 节点、外面的机器（与它上面的脚本）、数据库与缓存到各自的页；其余类型没有页面。域名由后端对好（成员与故障链的 host）。
 */
import { paths } from "@/lib/paths";

export function memberHref(type: string, namespace: string, name: string, host?: string | null): string | null {
  switch (type) {
    case "ingress":
      if (host) return paths.slo(host);
      return namespace ? paths.resources(type, { namespace, name }) : null;
    case "external":
      return host ? paths.slo(host) : null;
    case "runtime":
      return namespace ? paths.service(namespace, name, "runtime") : null;
    case "pod":
    case "service":
      return namespace ? paths.resources(type, { namespace, name }) : null;
    case "node":
      return paths.node(name);
    case "node_hardware":
      return paths.node(name);
    case "machine_hardware":
      return paths.machine(name);
    case "node_disk": // 「节点/挂载点」
      return paths.node(name.split("/")[0]);
    case "middleware": { // 名字写成「种类/名字」
      const [kind, ...rest] = name.split("/");
      return namespace && rest.length > 0 ? paths.middleware([kind, namespace, ...rest].join("/")) : null;
    }
    case "machine":
      return paths.machine(name);
    case "machine_script": // 名字写成「机器/脚本」「机器/容器」
    case "machine_container":
    case "machine_disk":
      return paths.machine(name.split("/")[0]);
  }
  return null;
}

/** 同上，工作负载到资源页的抽屉 */
export function objectHref(type: string, namespace: string, name: string, host?: string | null): string | null {
  if (type === "deployment" || type === "statefulset" || type === "daemonset") return paths.resources(type, { namespace, name });
  return memberHref(type, namespace, name, host);
}
