/**
 * 调查的原因分直接原因与根本原因两栏的英文说法。形状与 ui-cause-zh.ts 相同。
 */
import type { causePhrasesZh } from "./ui-cause-zh";

/** 交的报告被退回时，原因那几栏的叫法（并进 incidents.investigation.parts） */
export const causePartsEn: Record<string, string> = { directCause: "direct cause", rootCause: "root cause", causeGap: "what’s missing" };

/** 引用调查原因的句子（并进 insight.codes） */
export const causePhrasesEn: typeof causePhrasesZh = {
  "brief.incident_investigation": "Root cause from the investigation: {statement}",
  "brief.incident_investigation_earlier": "Root cause from the previous round ({at}): {statement} (this round has no result yet)",
  "brief.incident_root_cause": "The investigation found the root cause: {statement}",
  "brief.incident_direct_cause": "The investigation found the direct cause: {statement} (the root cause is still uncertain)",
  "brief.incident_cause_likely": "The investigation hasn’t found the cause. Most likely: {statement}",
  "brief.incident_cause_gap": "The investigation hasn’t found the cause. Still missing: {gap}",
  "brief.incident_cause_earlier": "This round has no investigation result yet. From the previous round ({at}): ",
  "why.investigation_root": "The investigation places the root cause here ({pct}% confidence): {statement}",
  "why.investigation_direct": "The investigation places the direct cause here ({pct}% confidence): {statement}",
};
