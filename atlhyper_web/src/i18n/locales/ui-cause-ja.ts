/**
 * 調査の原因を「直接の原因」「根本原因」に分けた表現。形は ui-cause-zh.ts と同じ。
 */
import type { causePhrasesZh } from "./ui-cause-zh";

export const causePartsJa: Record<string, string> = { directCause: "直接の原因", rootCause: "根本原因", causeGap: "足りない情報" };

export const causePhrasesJa: typeof causePhrasesZh = {
  "why.investigation_root": "調査の見立てでは根本原因はここ（確度 {pct}%）：{statement}",
  "why.investigation_direct": "調査の見立てでは直接の原因はここ（確度 {pct}%）：{statement}",
};
