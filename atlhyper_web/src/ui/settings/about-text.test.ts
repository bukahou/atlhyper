import { describe, expect, it } from "vitest";
import { uiZh } from "@/i18n/locales/ui-zh";
import { uiJa } from "@/i18n/locales/ui-ja";
import { aboutDetailParams } from "./about-text";

const fmt = { uptime: (s: number) => `${s}s`, since: (s: number) => `${s}s ago`, listSep: "、" };

describe("关于页「各部分现在的状态」的参数", () => {
  it("信号旧了时写信号的中日文名，不写内部键", () => {
    const zh = aboutDetailParams({ signals: ["metrics", "k8s"] }, uiZh.pops.signals, fmt);
    expect(zh.signals).toBe("指标、K8s 资源");
    const ja = aboutDetailParams({ signals: ["traces", "slo"] }, uiJa.pops.signals, fmt);
    expect(ja.signals).toBe(`${uiJa.pops.signals.traces}、${uiJa.pops.signals.slo}`);
  });

  it("其它参数照旧", () => {
    expect(aboutDetailParams({ uptimeSeconds: 5, lastSeenSeconds: 7, provider: "claude" }, uiZh.pops.signals, fmt)).toEqual({ uptime: "5s", ago: "7s ago", signals: "", provider: "claude" });
  });
});
