/**
 * 调查结论里的建议现在还适不适用（纯函数）：哪种、从什么时候起由后端给（adviceStatus / adviceChangedAt），这里只按码取模板、填时刻。
 */
import type { components } from "@/types/api.gen";
import { fillTemplate } from "./view-format";

/** 规格生成的建议时效码（current / recovered / closed / earlier_round / 空串） */
type AdviceStatus = components["schemas"]["IncidentInvestigation"]["adviceStatus"];
/** 建议可能不再适用的几种：每一种都要有说法（规格加一种时这里少键编译不过） */
type StaleAdvice = Exclude<AdviceStatus, "current" | "">;
/** 查的时候事件就已变了（recovered / recurred）；没变为空串 */
type Outdated = Exclude<components["schemas"]["IncidentInvestigation"]["outdated"], "">;

export type AdviceTexts = {
  /** 建议是什么时候写的 */
  writtenAt: string;
} & Record<StaleAdvice, string>;

export interface AdviceInput {
  adviceStatus?: AdviceStatus;
  adviceChangedAt?: string;
  startedAt: string;
  /** 按几点的情况查的；旧的主控不给时按写完的时刻 */
  evidenceAt?: string;
}

export interface ConclusionInput extends AdviceInput {
  outdated?: Outdated | "";
}

export type ConclusionTexts = Record<Outdated | "earlier_round", string>;

const asOf = (x: AdviceInput) => x.evidenceAt || x.startedAt;

/**
 * 原因那一节上方的说明：查的时候事件就已变了（没有据此给可执行的改动）、或是上一轮的结论；还是这一轮、没变过的为空串。
 * 查完之后才恢复的不说（结论仍是这一次的原因），建议那一节另有说明
 */
export function conclusionNote(x: ConclusionInput, texts: ConclusionTexts, format: (iso: string) => string): string {
  const which = x.outdated || (x.adviceStatus === "earlier_round" ? x.adviceStatus : "");
  if (!which) return "";
  return fillTemplate(texts[which], { time: format(asOf(x)), since: x.adviceChangedAt ? format(x.adviceChangedAt) : "" });
}

/** 建议那一节上方的说明：current 或没有结论时为空串；时刻按 format 写（显示时区由调用方定） */
export function adviceNote(x: AdviceInput, texts: AdviceTexts, format: (iso: string) => string): string {
  const status = x.adviceStatus ?? "";
  if (status === "" || status === "current") return "";
  return fillTemplate(texts[status], { time: format(asOf(x)), since: x.adviceChangedAt ? format(x.adviceChangedAt) : "" });
}

/** 建议是什么时候写的那一行（没有结论的时刻时为空串） */
export function adviceWrittenAt(x: AdviceInput, texts: AdviceTexts, format: (iso: string) => string): string {
  return x.startedAt ? fillTemplate(texts.writtenAt, { time: format(x.startedAt) }) : "";
}
