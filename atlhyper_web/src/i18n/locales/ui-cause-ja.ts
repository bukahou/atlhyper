/**
 * 調査の原因を「直接の原因」「根本原因」に分けた表現。形は ui-cause-zh.ts と同じ。
 */
import type { causePhrasesZh } from "./ui-cause-zh";

export const causePartsJa: Record<string, string> = { directCause: "直接の原因", rootCause: "根本原因", causeGap: "足りない情報" };

export const causePhrasesJa: typeof causePhrasesZh = {
  "brief.incident_investigation": "調査で特定した根本原因：{statement}",
  "brief.incident_investigation_earlier": "前の一連（{at}）の調査で特定した根本原因：{statement}（今回の一連の調査結論はまだありません）",
  "brief.incident_root_cause": "調査で根本原因を特定：{statement}",
  "brief.incident_direct_cause": "調査で直接の原因を特定：{statement}（根本原因はまだ不明）",
  "brief.incident_cause_likely": "調査では原因を特定できていません。最も可能性が高いもの：{statement}",
  "brief.incident_cause_gap": "調査では原因を特定できていません。足りない情報：{gap}",
  "brief.incident_cause_earlier": "今回の一連の調査結論はまだありません。前の一連（{at}）の結論：",
  "why.investigation_root": "調査の見立てでは根本原因はここ（確度 {pct}%）：{statement}",
  "why.investigation_direct": "調査の見立てでは直接の原因はここ（確度 {pct}%）：{statement}",
};
