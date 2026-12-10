/**
 * 清单里后端给的状态（status{tone, code}）：代码按语言文件写成话，正常的不上色。几类清单共用。
 */
import type { useI18n } from "@/i18n/context";
import { Tag } from "@/ui/primitives/basic";
import { toneOf } from "../KindTable";

export type ResourceTexts = ReturnType<typeof useI18n>["t"]["ui"]["resources"];

export function statusTag(kind: string, st: { tone: string; code: string }, s: ResourceTexts) {
  const tone = toneOf(st.tone);
  return <Tag tone={tone === "ok" ? "" : tone}>{s.status[kind]?.[st.code] ?? st.code}</Tag>;
}
