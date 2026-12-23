/**
 * 调查的原因分直接原因与根本原因两栏的说法：退回时的栏名、并进页顶结论句的几句。主卡里两行的标签在 ui-incident-page-zh.ts
 */

/** 交的报告被退回时，原因那几栏的叫法（并进 incidents.investigation.parts） */
export const causePartsZh: Record<string, string> = { directCause: "直接原因", rootCause: "根本原因", causeGap: "还差什么" };

/** 引用调查原因的句子（并进 insight.codes）。investigation 与 investigation_root：以前只有一句的报告也用 */
export const causePhrasesZh = {
  "brief.incident_investigation": "调查定的根因：{statement}",
  "brief.incident_investigation_earlier": "上一轮（{at}）调查定的根因：{statement}（这一轮还没有调查结论）",
  "brief.incident_root_cause": "调查查清了根本原因：{statement}",
  "brief.incident_direct_cause": "调查查清了直接原因：{statement}（根本原因还不确定）",
  "brief.incident_cause_likely": "调查还没查清原因，最可能：{statement}",
  "brief.incident_cause_gap": "调查还没查清原因，还差：{gap}",
  "brief.incident_cause_earlier": "这一轮还没有调查结论，上一轮（{at}）的是：",
  "why.investigation_root": "调查认为根因在这里（把握 {pct}%）：{statement}",
  "why.investigation_direct": "调查认为直接原因在这里（把握 {pct}%）：{statement}",
};
