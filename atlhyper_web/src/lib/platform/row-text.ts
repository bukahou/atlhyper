/**
 * 「集群底层」一句话：后端给代码与参数，句子模板在语言文件；这里只把参数写成人看的样子
 * （ms 是毫秒，since 是时刻，measure 是磁盘看的哪个数，reason 是丢包的原因，node / from 为空串时用语言文件里的叫法）。
 */
import type { PlatformPhrase } from "@/types/platform";
import type { UiTranslations } from "@/types/i18n-ui";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";

type PlatformCopy = UiTranslations["platform"];

/** 不认识的代码（后端比页面新）没有模板，返回空串，由调用方写「不知道」 */
export function platformText(phrase: PlatformPhrase, copy: PlatformCopy, units: { ms: string; s: string }, now: Date): string {
  const template: string | undefined = copy.words[phrase.code];
  if (!template) return "";
  const params: Record<string, string | number> = {};
  for (const [name, value] of Object.entries(phrase.params)) {
    if (name === "ms" && typeof value === "number") params[name] = msText(value, units);
    else if (name === "since" && typeof value === "string") params[name] = shortDateTime(value, now);
    else if (name === "measure" && typeof value === "string") params[name] = copy.measures[value] ?? copy.measures.write;
    else if (name === "reason" && typeof value === "string") params[name] = copy.dropReasons[value] ?? value;
    else if (name === "node" && value === "") params[name] = copy.unnamedNode;
    else if (name === "from" && value === "") params[name] = copy.unnamedFrom;
    else if (typeof value === "string" || typeof value === "number") params[name] = value;
  }
  return fill(template, params);
}
