/**
 * 拓扑归并（依赖链上的源头与受影响的事件）写成话（纯函数）：几起由后端给，这里只填模板。
 */
import { fillTemplate } from "./view-format";

/** 列表里源头那一行下面的一句：受影响 N 起（linkedCount，曾经归到过的都算）；没有归到它下面的为空串 */
export function listImpactedFoldText(x: { linkedCount: number }, template: string): string {
  return x.linkedCount > 0 ? fillTemplate(template, { n: x.linkedCount }) : "";
}
