import { describe, expect, it } from "vitest";
import type { Machine, MachineScript } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { scriptsSummary, scriptState, scriptUsual } from "./script-text";

const now = new Date("2026-12-29T06:00:00Z");
const script = (over: Partial<MachineScript>): MachineScript => ({
  kind: "cron", name: "backup", user: "root", builtin: false, quiet: false, state: "ok", lastStartAt: "2026-12-29T05:00:00Z", seconds: 4, exitCode: 0, usualSeconds: null, everySeconds: null,
  judging: "on", expectedAt: null, failures: 0, runs: 2, ...over,
});

describe("一个脚本写成几句", () => {
  const t = getTranslations("zh");
  it.each<[string, Partial<MachineScript>, string, string]>([
    ["成功", {}, "ok", "成功"],
    ["失败，知道退出码", { state: "failed", exitCode: 1 }, "crit", "失败，退出码 1"],
    ["定时器失败，不知道退出码", { state: "failed", exitCode: null }, "crit", "失败"],
    ["没按时跑", { state: "late", expectedAt: "2026-12-29T03:20:00Z" }, "warn", "晚了 2 小时 40 分钟"],
    ["还没有看到它跑过", { state: "never" }, "", "还没有看到它跑过"],
  ])("%s", (_name, over, tone, text) => expect(scriptState(script(over), now, t)).toEqual({ tone, text }));

  it.each<[string, Partial<MachineScript>, string]>([
    ["两样都知道；差一秒的写成整小时", { everySeconds: 3599, usualSeconds: 30 }, "约每 1 小时，用 30 秒"],
    ["定时器的只知道多久一次", { everySeconds: 86400 }, "约每 1 天"],
    ["说不出多久一次", { usualSeconds: 725 }, "用 12 分钟"],
    ["都说不出来", {}, "看到过 2 次"],
    ["一次都没有", { runs: 0 }, ""],
  ])("平时：%s", (_name, over, text) => expect(scriptUsual(script(over), t)).toBe(text));

  it.each<[string, Machine["scripts"], ReturnType<typeof scriptsSummary>]>([
    ["还没有看到过", null, null],
    ["都好", { own: 4, failed: 0, late: 0 }, { tone: "", text: "4 个都正常" }],
    ["没有自己的", { own: 0, failed: 0, late: 0 }, { tone: "", text: "没有" }],
    ["失败的与没跑的", { own: 5, failed: 1, late: 2 }, { tone: "crit", text: "1 个失败、2 个没按时跑" }],
    ["只有没跑的", { own: 5, failed: 0, late: 1 }, { tone: "warn", text: "1 个没按时跑" }],
  ])("列表：%s", (_name, scripts, want) => expect(scriptsSummary({ scripts } as Machine, t)).toEqual(want));
});
