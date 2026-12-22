/**
 * 调查结论里的建议现在还适不适用（纯函数）：哪种、从什么时候起由后端给（adviceStatus / adviceChangedAt），这里只按码取模板、填时刻。
 */
import type { components } from "@/types/api.gen";
import { fillTemplate } from "./view-format";

/** 规格生成的建议时效码（current / recovered / closed / earlier_round / 空串） */
type AdviceStatus = components["schemas"]["IncidentInvestigation"]["adviceStatus"];
/** 建议可能不再适用的几种：每一种都要有说法（规格加一种时这里少键编译不过） */
type StaleAdvice = Exclude<AdviceStatus, "current" | "">;

export type AdviceTexts = {
  /** 建议是什么时候写的 */
  writtenAt: string;
} & Record<StaleAdvice, string>;

export interface AdviceInput {
  adviceStatus?: AdviceStatus;
  adviceChangedAt?: string;
  startedAt: string;
}

/** 建议那一节上方的说明：current 或没有结论时为空串；时刻按 format 写（显示时区由调用方定） */
export function adviceNote(x: AdviceInput, texts: AdviceTexts, format: (iso: string) => string): string {
  const status = x.adviceStatus ?? "";
  if (status === "" || status === "current") return "";
  return fillTemplate(texts[status], { time: format(x.startedAt), since: x.adviceChangedAt ? format(x.adviceChangedAt) : "" });
}

/** 建议是什么时候写的那一行（没有结论的时刻时为空串） */
export function adviceWrittenAt(x: AdviceInput, texts: AdviceTexts, format: (iso: string) => string): string {
  return x.startedAt ? fillTemplate(texts.writtenAt, { time: format(x.startedAt) }) : "";
}

/**
 * 「下一步 / 做了什么」卡里「其它办法」（调查给的、没法直接执行的建议）怎么出：调查结论已出时这些建议已在调查卡的「下一步」里逐条列出，
 * 这里只留一句指过去的话（pointer）；结论没出时逐条列（list）；没有这类建议时什么都不出（none）
 */
export function otherAdviceMode(x: { status: string; proposals: { change?: unknown }[] } | undefined): "none" | "pointer" | "list" {
  if (!x || !x.proposals.some((p) => !p.change)) return "none";
  return x.status === "done" ? "pointer" : "list";
}
