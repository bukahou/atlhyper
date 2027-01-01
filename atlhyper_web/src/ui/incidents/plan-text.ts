/**
 * 方案改动的一句话写法（纯函数，只做展示映射）：后端给的是类型化的改动，这里按类型套模板。
 */
import type { PlanChange } from "@/api/plans";
import { fill } from "@/lib/format/template";

export interface ChangeCopy {
  scale: string;
  update_image: string;
  restart: string;
  set_resources: string;
  rollback_image: string;
  capture_profile: string;
  /** 回滚的镜像还没定（AI 的建议里不带镜像，建成方案时才从版本历史里定） */
  rollback_pending: string;
  item: string;
  itemSep: string;
  parts: Record<string, string>;
  keys: Record<string, string>;
}

/** kinds：剖析种类的显示名（抓剖析用） */
export function changeText(c: PlanChange, copy: ChangeCopy, kinds: Record<string, string> = {}): string {
  const target = `${c.target.namespace}/${c.target.name}`;
  switch (c.kind) {
    case "scale":
      return fill(copy.scale, { target, n: c.replicas ?? "—" });
    case "update_image":
      return fill(copy.update_image, { target, container: c.container ?? "", image: c.image ?? "" });
    case "restart":
      return fill(copy.restart, { target });
    case "capture_profile":
      return fill(copy.capture_profile, { service: c.service ?? "", kind: kinds[c.profileKind ?? ""] ?? c.profileKind ?? "" });
    case "rollback_image":
      return c.image ? fill(copy.rollback_image, { target, container: c.container ?? "", image: c.image }) : fill(copy.rollback_pending, { target, container: c.container ?? "" });
    case "set_resources": {
      const items: string[] = [];
      for (const part of ["requests", "limits"] as const) {
        for (const [key, value] of Object.entries(c[part] ?? {})) {
          items.push(fill(copy.item, { part: copy.parts[part] ?? part, key: copy.keys[key] ?? key, value }));
        }
      }
      return fill(copy.set_resources, { target, container: c.container ?? "", items: items.join(copy.itemSep) });
    }
  }
}
