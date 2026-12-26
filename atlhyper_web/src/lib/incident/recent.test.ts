import { describe, expect, it } from "vitest";
import type { Incident } from "@/api/aiops";
import { homeZh } from "@/i18n/locales/ui-home-zh";
import { incidentListZh } from "@/i18n/locales/ui-incident-list-zh";
import { recentNote } from "./recent";

const texts = { copy: homeZh.recent, list: incidentListZh, lasted: "6 分钟", ended: "", hidden: false };
const incident = (x: Partial<Incident>) => ({ state: "stable", clearing: null, cause: { state: "found", statement: "测试接口一调就崩", gap: "" }, ...x }) as Incident;

describe("最近出过的事下面那行小字", () => {
  it("好了的写坏了多久，查清的写原因", () => expect(recentNote(incident({}), texts)).toBe("6 分钟后好了 · 测试接口一调就崩"));
  it("没查清、没查过的只写到哪一步，不铺开还差什么", () => {
    expect(recentNote(incident({ cause: { state: "unclear", statement: "可能是隧道", gap: "还差隧道日志" } }), texts)).toBe("6 分钟后好了 · 没查清");
    expect(recentNote(incident({ cause: { state: "none", statement: "", gap: "" } }), texts)).toBe("6 分钟后好了 · 没有查");
  });
  it("没有权限看结论的只写查没查清", () => expect(recentNote(incident({}), { ...texts, hidden: true })).toBe("6 分钟后好了 · 查清了"));
  it("不是正常恢复的（失联关闭、当作新的平时、还在观察）照实写，不说好了", () => expect(recentNote(incident({}), { ...texts, ended: "失联关闭" })).toBe("失联关闭 · 测试接口一调就崩"));
  it("还没好的写已经多久", () => expect(recentNote(incident({ state: "incident", cause: null }), texts)).toBe("还没好，已经 6 分钟"));
});
