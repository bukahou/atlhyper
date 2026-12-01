/**
 * 复盘导出成 Markdown（纯函数：结构化的复盘 + 当前语言的文案 → 文本；内容都来自后端）
 */
import type { Postmortem } from "@/api/postmortem";
import { fill } from "@/ui/format/template";

export interface PostmortemMdCopy {
  md: { title: string; incident: string; times: string; drafted: string };
  times: { detect: string; notify: string; ack: string; recover: string };
  sections: { summary: string; impact: string; rootCause: string; recovery: string; improvements: string };
  actionItems: string;
  owner: string;
  nothing: string;
  unknown: string;
}

export interface PostmortemMdContext {
  subject: string;
  severity: string;
  started: string;
  duration: (seconds: number) => string;
}

export function postmortemMarkdown(p: Postmortem, ctx: PostmortemMdContext, c: PostmortemMdCopy): string {
  const lines: string[] = [`# ${fill(c.md.title, { subject: ctx.subject })}`, "", fill(c.md.incident, { id: p.incidentId, severity: ctx.severity, started: ctx.started }), ""];
  const t = p.times;
  lines.push(`## ${c.md.times}`, "");
  for (const [label, v] of [
    [c.times.detect, t.detectSeconds],
    [c.times.notify, t.notifySeconds],
    [c.times.ack, t.ackSeconds],
    [c.times.recover, t.recoverSeconds],
  ] as const) {
    lines.push(`- ${label}：${v == null ? c.unknown : ctx.duration(v)}`);
  }
  lines.push("");
  const s = p.sections;
  for (const [title, text] of [
    [c.sections.summary, s.summary],
    [c.sections.impact, s.impact],
    [c.sections.rootCause, s.rootCause],
    [c.sections.recovery, s.recovery],
  ] as const) {
    lines.push(`## ${title}`, "", text.trim() || c.nothing, "");
  }
  lines.push(`## ${c.sections.improvements}`, "");
  lines.push(...(s.improvements.length ? s.improvements.map((x) => `- ${x}`) : [c.nothing]), "");
  lines.push(`## ${c.actionItems}`, "");
  lines.push(...(p.actionItems.length ? p.actionItems.map((it) => `- [ ] ${it.text}${it.ownerName ? `（${c.owner}：${it.ownerName}）` : ""}`) : [c.nothing]), "");
  if (p.draftedBy) lines.push(`_${fill(c.md.drafted, { model: p.draftedBy.model })}_`, "");
  return lines.join("\n");
}
