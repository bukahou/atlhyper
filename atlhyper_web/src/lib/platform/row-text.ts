/**
 * 「集群底层」一行写成话：后端给代码与参数，句子模板在语言文件；这里只把参数写成人看的样子
 * （ms 是毫秒，since 是时刻，measure 是磁盘看的哪个数，node / from 为空串时用语言文件里的叫法）。
 */
import type { PlatformRow } from "@/types/platform";
import type { UiTranslations } from "@/types/i18n-ui";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";

type PlatformCopy = UiTranslations["platform"];

/** 不认识的代码（后端比页面新）没有模板，返回空串，由调用方写「不知道」 */
export function platformRowText(row: PlatformRow, copy: PlatformCopy, units: { ms: string; s: string }, now: Date): string {
  const template: string | undefined = copy.words[row.text.code];
  if (!template) return "";
  const params: Record<string, string | number> = {};
  for (const [name, value] of Object.entries(row.text.params)) {
    if (name === "ms" && typeof value === "number") params[name] = msText(value, units);
    else if (name === "since" && typeof value === "string") params[name] = shortDateTime(value, now);
    else if (name === "measure" && typeof value === "string") params[name] = copy.measures[value] ?? copy.measures.write;
    else if (name === "node" && value === "") params[name] = copy.unnamedNode;
    else if (name === "from" && value === "") params[name] = copy.unnamedFrom;
    else if (typeof value === "string" || typeof value === "number") params[name] = value;
  }
  return fill(template, params);
}
