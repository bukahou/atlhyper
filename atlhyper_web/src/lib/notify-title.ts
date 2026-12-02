import type { NotifyDelivery } from "@/types/notify";
import { fill } from "@/ui/format/template";

/** 发送记录的标题：有代码时按语言文件写成句子（参数由后端给），改版前的旧记录或不认识的代码照原文 */
export function deliveryTitleText(d: Pick<NotifyDelivery, "alertTitle" | "title">, titles: Record<string, string>): string {
  const template = d.title ? titles[d.title.code] : undefined;
  return d.title && template ? fill(template, d.title.params) : d.alertTitle;
}
