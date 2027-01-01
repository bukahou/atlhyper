/**
 * 环境体检的一句话：后端给代码与参数，句子模板在语言文件；这里只把参数写成人看的样子
 * （used、free 是字节，at 是时刻，seconds 是过去多少秒；几个名字用本语言的标点连起来，后面还有的写一共几个）。
 */
import type { EnvironmentKey, EnvironmentPhrase } from "@/types/environment";
import type { UiTranslations } from "@/types/i18n-ui";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";

type Copy = Pick<UiTranslations, "environment" | "join" | "time">;

function shown(name: string, value: unknown, params: Record<string, unknown>, ui: Copy, now: Date): string | number | undefined {
  if (Array.isArray(value)) {
    const list = value.join(ui.join.list);
    const total = params.count;
    return typeof total === "number" && total > value.length ? fill(ui.environment.more, { list, count: total }) : list;
  }
  if (typeof value === "number") {
    if (name === "used" || name === "free") return formatBytes(value, 1);
    if (name === "seconds") return ago(new Date(now.getTime() - value * 1000).toISOString(), now, ui.time.ago);
    return value;
  }
  if (typeof value !== "string") return undefined;
  if (name === "at") return shortDateTime(value, now);
  if (name === "distribution" && value === "") return ui.environment.kubernetes;
  return value;
}

function paramsOf(params: Record<string, unknown>, ui: Copy, now: Date): Record<string, string | number> {
  const out: Record<string, string | number> = {};
  for (const [name, value] of Object.entries(params)) {
    const text = shown(name, value, params, ui, now);
    if (text !== undefined) out[name] = text;
  }
  return out;
}

/** 不认识的代码（后端比页面新）没有模板，返回空串 */
export function environmentText(phrase: EnvironmentPhrase, ui: Copy, now: Date): string {
  const template: string | undefined = ui.environment.words[phrase.code];
  return template ? fill(template, paramsOf(phrase.params, ui, now)) : "";
}

/** 一样东西的名字；有的名字里带着几个、哪几个 */
export function environmentName(key: EnvironmentKey, about: Record<string, unknown>, ui: Copy, now: Date): string {
  const template: string | undefined = ui.environment.names[key];
  return template ? fill(template, paramsOf(about, ui, now)) : key;
}
