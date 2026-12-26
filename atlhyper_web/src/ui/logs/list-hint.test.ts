import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import { containerLogsNote, listHint, rowTimes } from "./list-hint";

const s = zh.ui.logs.list;

describe("日志列表右上角那一句", () => {
  it("实时时只说列出了几条：总数由柱图写，两处查的时刻不同，各写一个会对不上", () => {
    const text = listHint({ total: 561235, shown: 50, pausedTo: null }, s);
    expect(text).toBe("最新的 50 条 · 点一行展开");
    expect(text).not.toContain("561");
  });
  it("停下后写总数，并写明截到什么时候", () => {
    expect(listHint({ total: 561235, shown: 100, pausedTo: "17:03:20" }, s)).toBe("到 17:03:20 为止共 561,235 条，这里列出 100 条");
  });
  it("还没有结果、或全都列出来了：只说怎么用", () => {
    expect(listHint({ total: 0, shown: 0, pausedTo: null }, s)).toBe(s.hint);
    expect(listHint({ total: 8, shown: 8, pausedTo: null }, s)).toBe(s.hint);
  });
});

describe("展开一行后的时间", () => {
  it("第一行与列表同一个时区（设备时区），原始的 UTC 另起一行并标明", () => {
    const local = new Date(2026, 11, 22, 17, 3, 20, 123);
    expect(rowTimes(local.toISOString())).toEqual({ local: "12-22 17:03:20.123", utc: local.toISOString() });
  });
});

describe("没有列出容器日志的那一句", () => {
  it("没有权限、而这段时间里有：说另有几条，不让人以为没有日志", () => {
    expect(containerLogsNote(1204, false, s)).toBe(s.containerHidden);
  });
  it("按关键词搜时：说容器日志没有搜，不说搜出来几条", () => {
    expect(containerLogsNote(1204, true, s)).toBe(s.containerNotSearched);
  });
  it("看得到容器日志（后端不带这个数），或这段时间一条都没有：不说", () => {
    expect(containerLogsNote(undefined, false, s)).toBeNull();
    expect(containerLogsNote(0, true, s)).toBeNull();
  });
});
