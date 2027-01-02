/**
 * 节点结论里有不对才说的三样：连接跟踪表快满、没在对时、有进程因内存不够被系统终止。后端给了才写，三种语言各有一句。
 */
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Insight } from "@/api/insight";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";

let t: unknown = zh;
vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t, language: "zh" }) }));
const { InsightView } = await import("./InsightLine");

const line = (headline: string, params: object, detail: { code: string; params: object }[] = []) =>
  renderToStaticMarkup(createElement(InsightView, { insight: { tone: "ok", headline: { code: headline, params }, detail, actions: [] } as unknown as Insight })).replace(/<[^>]+>/g, "");

beforeEach(() => void (t = zh));

describe("节点结论里的三样", () => {
  it("后端给了哪一样就写哪一样", () => {
    const said = line("node.conntrack", { pct: 92.4 }, [{ code: "node.clock_unsynced", params: {} }, { code: "node.oom_killed", params: { count: 3, hours: 24 } }]);
    expect(said).toContain("连接跟踪表用到 92.4%");
    expect(said).toContain("系统时钟没有在对时");
    expect(said).toContain("最近 24 小时有 3 个进程因为内存不够被系统终止");
  });

  it("都正常时一样都不提", () => {
    const said = line("node.ok", {}, [{ code: "node.usage", params: { cpuPct: 12, memoryPct: 44 } }, { code: "node.hardware_ok", params: {} }]);
    expect(said).toBe("一切正常。CPU 用了 12%，内存 44%。硬件检查全部通过。");
  });

  it("日文、英文各有一句，英文按个数变单复数", () => {
    t = ja;
    expect(line("node.conntrack", { pct: 92.4 })).toContain("92.4%");
    expect(line("node.clock_unsynced", {})).toContain("NTP");
    t = en;
    expect(line("node.oom_killed", { count: 1, hours: 24 })).toContain("In the last 24 hours, the system killed 1 process for");
    expect(line("node.oom_killed", { count: 3, hours: 1 })).toContain("In the last 1 hour, the system killed 3 processes for");
  });
});
