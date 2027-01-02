/**
 * 外面的机器顶上那一句：系统里不对的（连接跟踪表快满、没在对时、最近有进程被终止）由后端给，原样写成话；都好时整句不出。
 */
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";

let t: unknown = zh;
vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t, language: "zh" }) }));
const { MachineLine } = await import("./MachineLine");

const NOTES = [
  { code: "node.conntrack", params: { pct: 92.4 } },
  { code: "node.clock_unsynced", params: {} },
  { code: "node.oom_killed", params: { count: 3, hours: 24 } },
];
const line = (notes: object[], state = "ok") =>
  renderToStaticMarkup(
    createElement(MachineLine, { machine: { name: "vm-1", state, lastSeenAt: "2026-11-30T05:10:00Z", diskPct: null }, intake: "ok", detail: { machine: { name: "vm-1" }, notes, scripts: [], containers: null } } as never),
  ).replace(/<[^>]+>/g, "");

beforeEach(() => void (t = zh));

describe("外面的机器顶上那一句", () => {
  it("后端给了哪几样就写哪几样，接成一句", () => {
    const said = line(NOTES);
    for (const part of ["连接跟踪表用到 92.4%", "系统时钟没有在对时", "最近 24 小时有 3 个进程因为内存不够被系统终止"]) expect(said).toContain(part);
    expect(line(NOTES.slice(2))).not.toContain("连接跟踪表");
  });

  it("日文、英文各有一句", () => {
    t = ja;
    expect(line(NOTES)).toContain("直近 24 時間に 3 個のプロセス");
    t = en;
    expect(line(NOTES)).toContain("In the last 24 hours, the system killed 3 processes for");
  });

  it("都好时不占地方；没有声音时只说没有声音", () => {
    expect(line([])).toBe("");
    expect(line(NOTES, "silent")).not.toContain("连接跟踪表");
  });
});
