/**
 * 首页机器卡名字下面那一行：连接跟踪表快满、没在对时写出来，几样都写、有一样严重就标红；没有声音、盘要注意的排在它们前面，只写一行。
 */
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { HomeMachine } from "@/api/overview";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";

let t: unknown = zh;
vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t, language: "zh" }) }));
vi.mock("@/hooks/useCurrentCluster", () => ({ useCurrentCluster: () => ({ clusterId: "east", hasCluster: true, listLoaded: true, listFailed: false }) }));
const { homeMachinesQuery } = await import("@/queries/overview");
const { HomeMachines } = await import("./HomeMachines");

const FULL = { code: "conntrack", tone: "warn" } as const;
const CLOCK = { code: "clock_unsynced", tone: "crit" } as const;
const machine = (over: object) =>
  ({ name: "node-a", outside: false, state: "ok", status: { code: "ok", tone: "ok" }, cpuPct: 12, cpuPending: false, memoryPct: 40, diskPct: 30, diskTone: "ok", silentSince: null, health: null, namedVolume: null, system: [], ...over }) as unknown as HomeMachine;
const html = (over: object) => {
  const client = new QueryClient();
  client.setQueryData(homeMachinesQuery("east").queryKey, { machines: [machine(over)], nodesMissing: false } as never);
  return renderToStaticMarkup(createElement(QueryClientProvider, { client }, createElement(HomeMachines, { clusterId: "east", className: "" })));
};

beforeEach(() => void (t = zh));

describe("机器卡名字下面那一行", () => {
  it("两样都不对的都写，有一样严重就标红；只是快满的标黄", () => {
    expect(html({ system: [FULL, CLOCK] })).toContain('<span class="crit">连接跟踪表快满；系统时钟没在对时</span>');
    expect(html({ system: [FULL] })).toContain('<span class="warn">连接跟踪表快满</span>');
  });

  it("日文、英文写的是同样两样", () => {
    t = ja;
    expect(html({ system: [FULL, CLOCK] })).toContain("接続追跡テーブル逼迫；時刻が未同期");
    t = en;
    expect(html({ system: [FULL, CLOCK] })).toContain("Connection table nearly full; Clock not synced");
  });

  it("都正常的不写；没有声音的只说没有声音", () => {
    expect(html({})).not.toContain("连接跟踪表");
    const silent = html({ system: [FULL], state: "silent", silentSince: "2026-11-30T05:10:00Z" });
    expect(silent).toContain(zh.ui.home.machines.silent.split("{at}")[0]);
    expect(silent).not.toContain("连接跟踪表快满");
  });
});
