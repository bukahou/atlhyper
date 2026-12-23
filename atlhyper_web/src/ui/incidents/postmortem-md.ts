/**
 * 复盘导出成 Markdown（纯函数：结构化的复盘 + 当前语言的文案 → 文本；内容都来自后端）
 */
import type { Postmortem } from "@/api/postmortem";
import { fill } from "@/ui/format/template";

export interface PostmortemMdCopy {
  md: { title: string; incident: string; times: string; drafted: string; line: string; note: string; owner: string };
  times: { detect: string; notify: string; ack: string; recover: string };
  sections: { summary: string; impact: string; rootCause: string; recovery: string; improvements: string };
  actionItems: string;
  owner: string;
  nothing: string;
  unknown: string;
  /** 失联关闭的事件恢复那一行（{at} = 关闭时刻） */
  recoverLost: string;
}

export interface PostmortemMdContext {
  subject: string;
  severity: string;
  started: string;
  duration: (seconds: number) => string;
  /** 时刻的显示写法（失联关闭的时刻） */
  stamp: (iso: string) => string;
}

/** 正文里的图片与 HTML 标签按文字导出：贴到别处时不会去加载外面的地址。链接、代码等别的写法照留 */
function plainMedia(text: string): string {
  return text.replaceAll("![", "!\\[").replace(/<(?=[a-zA-Z/!])/g, "\\<");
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
    lines.push(`- ${fill(c.md.line, { label, value: v == null ? c.unknown : ctx.duration(v) })}`);
  }
  // 失联关闭的事件：后端不给恢复时长（关闭不等于恢复），写明关闭时刻与不知道何时恢复
  if (t.lostClosedAt) lines[lines.length - 1] += fill(c.md.note, { text: fill(c.recoverLost, { at: ctx.stamp(t.lostClosedAt) }) });
  lines.push("");
  const s = p.sections;
  for (const [title, text] of [
    [c.sections.summary, s.summary],
    [c.sections.impact, s.impact],
    [c.sections.rootCause, s.rootCause],
    [c.sections.recovery, s.recovery],
  ] as const) {
    lines.push(`## ${title}`, "", plainMedia(text.trim()) || c.nothing, "");
  }
  lines.push(`## ${c.sections.improvements}`, "");
  lines.push(...(s.improvements.length ? s.improvements.map((x) => `- ${plainMedia(x)}`) : [c.nothing]), "");
  lines.push(`## ${c.actionItems}`, "");
  lines.push(...(p.actionItems.length ? p.actionItems.map((it) => `- [ ] ${plainMedia(it.text)}${it.ownerName ? fill(c.md.owner, { label: c.owner, name: it.ownerName }) : ""}`) : [c.nothing]), "");
  if (p.draftedBy) lines.push(`_${fill(c.md.drafted, { model: p.draftedBy.model })}_`, "");
  return lines.join("\n");
}
