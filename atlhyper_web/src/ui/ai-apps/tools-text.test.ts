import { describe, expect, it } from "vitest";
import type { GenAIToolItem, GenAITools } from "@/api/genai";
import { aiAppsJa } from "@/i18n/locales/ui-aiapps-ja";
import { aiAppsZh } from "@/i18n/locales/ui-aiapps-zh";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { toolErrorsText, toolNotesOf, toolSpeedText, toolTagsOf, toolUsesText } from "./tools-text";

const use = (key: string, service = "atlhyper-controller") => ({ service, namespace: "ns", environment: "dev", agent: key.startsWith("atlhyper.") ? key : "", entry: "", key });
const item = (over: Partial<GenAIToolItem>): GenAIToolItem => ({
  name: "query_cluster", service: "atlhyper-controller", namespace: "ns", environment: "dev", kind: "current", mcp: true, calls: 6, errors: [], errorCount: 0,
  p50Ms: 100, p95Ms: 1400, avgResultChars: 1400, uses: [], perInvestigation: 1.3, investigations: 3, usedIn: 2, ...over,
});
const tools = (over: Partial<GenAITools>): GenAITools => ({ items: [item({})], unused: [], traces: "ok", mcpCounted: true, mcpUnavailable: false, reusedConclusions: null, ...over });

describe("按工具一栏的文字", () => {
  it("哪种用途在用：用途的叫法与次数，经 MCP 的写 MCP", () => {
    const it1 = item({ uses: [{ use: use("atlhyper.incident_analysis"), calls: 3 }, { use: use("mcp"), calls: 2 }, { use: use("atlhyper.investigate"), calls: 1 }] });
    expect(toolUsesText(it1, aiAppsZh)).toBe("深度分析 3 · MCP 2 · 调查（提问） 1");
    expect(toolUsesText(item({ uses: [] }), aiAppsZh)).toBe("");
  });
  it("出错按类别写；没有时为空", () => {
    const e = item({ errorCount: 3, errors: [{ code: "not_found", count: 2, returned: true }, { code: "timeout", count: 1, returned: false }] });
    expect(toolErrorsText(e, aiAppsZh)).toBe("查不到对象 2、超时 1");
    expect(toolErrorsText(e, aiAppsJa)).toContain("2");
    expect(toolErrorsText(item({}), aiAppsZh)).toBe("");
  });
  it("快慢没有数据时写不知道的横线，不写成 0", () => {
    expect(toolSpeedText(item({}), servicesZh.units)).toBe("100 毫秒 / 1.4 秒");
    expect(toolSpeedText(item({ p50Ms: null, p95Ms: null }), servicesZh.units)).toBe("—");
  });
  it("开放给 MCP、交报告用的、别的服务的各标一句", () => {
    expect(toolTagsOf(item({}), aiAppsZh)).toBe("开放给 MCP");
    expect(toolTagsOf(item({ kind: "report", mcp: false }), aiAppsZh)).toBe("交报告用的");
    expect(toolTagsOf(item({ kind: "other", mcp: false, service: "assistant" }), aiAppsZh)).toContain("assistant");
    expect(toolTagsOf(item({ mcp: false }), aiAppsZh)).toBe("");
  });
  it("不知道与没有分开写：没有链路、旧版本、审计没读到、筛选后不算 MCP；沿用上一份结论的写省了多少", () => {
    expect(toolNotesOf(tools({}), false, aiAppsZh)).toEqual([]);
    expect(toolNotesOf(tools({ traces: "none" }), false, aiAppsZh).join()).toContain("不知道");
    expect(toolNotesOf(tools({ traces: "agent_outdated" }), false, aiAppsZh).join()).toContain("升级之后才有");
    expect(toolNotesOf(tools({ mcpCounted: false, mcpUnavailable: true }), false, aiAppsZh)).toHaveLength(1);
    expect(toolNotesOf(tools({ mcpCounted: false }), false, aiAppsZh).join()).toContain("不算经 MCP");
    expect(toolNotesOf(tools({}), true, aiAppsZh).join()).toContain("最新的一批");
    expect(toolNotesOf(tools({ reusedConclusions: { count: 2, tokens: 66000 } }), false, aiAppsZh).join()).toContain("2 次沿用了上一份结论");
    expect(toolNotesOf(tools({ reusedConclusions: { count: 2, tokens: 66000 } }), false, aiAppsZh).join()).toContain("66K");
    for (const n of toolNotesOf(tools({ traces: "none", mcpUnavailable: true, mcpCounted: false, reusedConclusions: { count: 2, tokens: 66000 } }), true, aiAppsJa)) expect(n).not.toContain("{");
  });
});
