/**
 * 调查的原因分直接原因与根本原因两栏的说法：退回时的栏名、并进页顶结论句的几句。主卡里两行的标签在 ui-incident-page-zh.ts
 */

/** 交的报告被退回时，原因那几栏的叫法（并进 incidents.investigation.parts） */
export const causePartsZh: Record<string, string> = { directCause: "直接原因", rootCause: "根本原因", causeGap: "还差什么" };

/** 引用调查原因的句子（并进 insight.codes）。investigation 与 investigation_root：以前只有一句的报告也用 */
export const causePhrasesZh = {
  "brief.incident_investigation": "调查定的根因：{statement}",
  "brief.incident_investigation_earlier": "上一轮（{at}）调查定的根因：{statement}（这一轮还没有调查结论）",
  "why.investigation_root": "调查认为根因在这里（把握 {pct}%）：{statement}",
  "why.investigation_direct": "调查认为直接原因在这里（把握 {pct}%）：{statement}",
};
