/**
 * AI 应用页「按工具」一栏的文字：次数、快慢、大小、出错都按后端给的数与代码出，⛔ 不在这里算；后端给 null 的写横线（不知道，不是 0）。
 */
import type { GenAIToolItem, GenAITools } from "@/api/genai";
import type { aiAppsZh } from "@/i18n/locales/ui-aiapps-zh";
import { compactNumber, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

type AIAppsText = typeof aiAppsZh;

/** 哪种用途调了几次：「深度分析 3 · MCP 2」 */
export function toolUsesText(it: GenAIToolItem, a: AIAppsText): string {
  return it.uses.map((u) => `${u.use.key === "mcp" ? a.tools.mcp : (a.kinds[u.use.key] ?? u.use.key)} ${u.calls}`).join(" · ");
}

/** 出错按类别：「查不到对象 2、超时 1」 */
export function toolErrorsText(it: GenAIToolItem, a: AIAppsText): string {
  return it.errors.map((e) => `${a.call.toolError[e.code] ?? e.code} ${e.count}`).join(a.tools.listSep);
}

export function toolSpeedText(it: GenAIToolItem, units: Parameters<typeof msText>[1]): string {
  return it.p50Ms === null || it.p95Ms === null ? "—" : `${msText(it.p50Ms, units)} / ${msText(it.p95Ms, units)}`;
}

/** 工具名下面那行小字：开放给 MCP、交报告用的、别的服务的（或已不在清单上） */
export function toolTagsOf(it: GenAIToolItem, a: AIAppsText): string {
  if (it.kind === "report") return a.tools.report;
  if (it.kind === "other") return fill(a.tools.other, { service: it.environment ? `${it.service} · ${it.environment}` : it.service });
  return it.mcp ? a.tools.exposed : "";
}

/** 表下面的几句：哪些是不知道、只统计了一部分、沿用上一份结论省了多少 */
export function toolNotesOf(tools: GenAITools, truncated: boolean, a: AIAppsText): string[] {
  const n = a.tools.notes;
  const out: string[] = [];
  if (tools.traces === "none") out.push(n.noTraces);
  if (tools.traces === "agent_outdated") out.push(n.agentOutdated);
  if (tools.mcpUnavailable) out.push(n.mcpUnavailable);
  else if (!tools.mcpCounted) out.push(n.mcpNotCounted);
  if (truncated) out.push(n.truncated);
  if (tools.reusedConclusions && tools.reusedConclusions.count > 0) {
    out.push(fill(n.reused, { n: tools.reusedConclusions.count, tokens: compactNumber(tools.reusedConclusions.tokens) }));
  }
  return out;
}
