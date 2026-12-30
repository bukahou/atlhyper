import { describe, expect, it } from "vitest";
import type { Machine } from "@/api/machines";
import { zh } from "@/i18n/locales/zh";
import { MOCK_MACHINES } from "@/mock/machines";
import { programText } from "./program-text";

const NOW = new Date("2026-12-30T08:00:00Z");
type Program = Machine["program"];
const base: Program = { version: "v1", state: "web", why: "", canUpdate: true, update: null };
const update = (over: Partial<NonNullable<Program["update"]>>) => ({ version: "v2", from: "v1", phase: "asked" as const, reason: "" as const, by: "alice", auto: false, askedAt: "2026-12-30T07:50:00Z", phaseAt: "2026-12-30T07:55:00Z", ...over });
const say = (over: Partial<Program>) => {
  const { version, line, tone } = programText({ ...MOCK_MACHINES.machines[0], program: { ...base, ...over } }, "v2", NOW, zh);
  return `${version} | ${line} | ${tone}`;
};

describe("programText", () => {
  it("没有在换的：与主控带着的比", () => {
    expect(say({})).toBe("v1 | 有新的：v2 | ");
    expect(say({ state: "by_command", why: "unsigned" })).toBe("v1 | 有新的：v2，要到机器上跑命令 | ");
    expect(say({ state: "newer", version: "v3" })).toBe("v3 | 比主控带着的 v2 还新 | ");
    expect(say({ state: "unknown", version: "local" })).toBe("local | 说不出新旧 | ");
    expect(say({ state: "current", version: "v2" })).toBe("v2 | 与主控带着的一样 | ");
  });
  it("还没有说过的不编；早先的装法说清是早先的", () => {
    expect(say({ state: "unknown", version: "" })).toBe("— |  | ");
    expect(say({ state: "by_command", version: "", why: "no_updater" })).toBe("早先的装法 | 有新的：v2，要到机器上跑命令 | ");
  });
  it("在换的写到哪一步了；换好的写什么时候", () => {
    expect(say({ update: update({ phase: "queued" }) })).toBe("v1 | 等前面的几台换完 | busy");
    expect(say({ update: update({ phase: "replacing" }) })).toBe("v1 | 换上了 v2，正在看成不成 | busy");
    expect(say({ state: "current", version: "v2", update: update({ phase: "done" }) })).toBe("v2 | 5 分钟前换成了 v2 | ");
  });
  it("没有换成的说出来；后来换好了的不再说", () => {
    expect(say({ update: update({ phase: "failed", reason: "exited" }) })).toBe("v1 | 没有换成 v2，用着的还是 v1 | warn");
    expect(say({ state: "current", version: "v2", update: update({ phase: "failed", reason: "exited" }) })).toBe("v2 | 与主控带着的一样 | ");
  });
  it("又有了更新的一版：上一次换成的不再提", () => {
    expect(say({ state: "web", update: update({ phase: "done", version: "v1" }) })).toBe("v1 | 有新的：v2 | ");
  });
});
