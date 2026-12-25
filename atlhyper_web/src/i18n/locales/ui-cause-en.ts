/**
 * 调查的原因分直接原因与根本原因两栏的英文说法。形状与 ui-cause-zh.ts 相同。
 */
import type { causePhrasesZh } from "./ui-cause-zh";

/** 交的报告被退回时，原因那几栏的叫法（并进 incidents.investigation.parts） */
export const causePartsEn: Record<string, string> = { directCause: "direct cause", rootCause: "root cause", causeGap: "what’s missing" };

/** 引用调查原因的句子（并进 insight.codes） */
export const causePhrasesEn: typeof causePhrasesZh = {
  "why.investigation_root": "The investigation places the root cause here ({pct}% confidence): {statement}",
  "why.investigation_direct": "The investigation places the direct cause here ({pct}% confidence): {statement}",
};
