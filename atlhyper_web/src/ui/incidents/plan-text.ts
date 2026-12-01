/**
 * 方案改动的一句话写法（纯函数，只做展示映射）：后端给的是类型化的改动，这里按类型套模板。
 */
import type { PlanChange } from "@/api/plans";
import { fill } from "@/ui/format/template";

export interface ChangeCopy {
  scale: string;
  update_image: string;
  restart: string;
  set_resources: string;
  item: string;
  parts: Record<string, string>;
  keys: Record<string, string>;
}

export function changeText(c: PlanChange, copy: ChangeCopy): string {
  const target = `${c.target.namespace}/${c.target.name}`;
  switch (c.kind) {
    case "scale":
      return fill(copy.scale, { target, n: c.replicas ?? "—" });
    case "update_image":
      return fill(copy.update_image, { target, container: c.container ?? "", image: c.image ?? "" });
    case "restart":
      return fill(copy.restart, { target });
    case "set_resources": {
      const items: string[] = [];
      for (const part of ["requests", "limits"] as const) {
        for (const [key, value] of Object.entries(c[part] ?? {})) {
          items.push(fill(copy.item, { part: copy.parts[part] ?? part, key: copy.keys[key] ?? key, value }));
        }
      }
      return fill(copy.set_resources, { target, container: c.container ?? "", items: items.join("、") });
    }
  }
}
