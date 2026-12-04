import type { NotifyDelivery } from "@/types/notify";
import { fill } from "@/ui/format/template";

/**
 * 发送记录的标题：有代码时按语言文件写成句子（参数由后端给），改版前的旧记录或不认识的代码照原文。
 * paramTexts：某个参数的取值 → 话（如 type 按主体类型、reason 按 K8s 事件原因），没列到的原样
 */
export function deliveryTitleText(
  d: Pick<NotifyDelivery, "alertTitle" | "title">,
  titles: Record<string, string>,
  paramTexts: Record<string, Record<string, string>> = {},
): string {
  const template = d.title ? titles[d.title.code] : undefined;
  if (!d.title || !template) return d.alertTitle;
  const params = Object.fromEntries(Object.entries(d.title.params).map(([k, v]) => [k, paramTexts[k]?.[v] ?? v]));
  return fill(template, params);
}
