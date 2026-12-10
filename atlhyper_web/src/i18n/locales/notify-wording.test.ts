/**
 * 「告警」只指用户自定的那条线（告警条件）；要发出去的东西一律叫「通知」（设置 · 通知、铃铛与发送记录）。
 * 容量页的「告警线」、SLO 的「告警」状态不是在说通知，不在这里管。
 */
import { describe, expect, it } from "vitest";
import { zhNotifications } from "./notify-zh";
import { jaNotifications } from "./notify-ja";
import { uiZh } from "./ui-zh";
import { uiJa } from "./ui-ja";

function strings(tree: unknown, out: string[] = []): string[] {
  if (typeof tree === "string") out.push(tree);
  else if (tree && typeof tree === "object") for (const v of Object.values(tree)) strings(v, out);
  return out;
}

describe("通知的叫法", () => {
  it("通知设置的文案里「告警」只出现在「告警条件」里", () => {
    expect(strings(zhNotifications).filter((s) => s.replace(/告警条件/g, "").includes("告警"))).toEqual([]);
    expect(strings(jaNotifications).filter((s) => s.replace(/アラート条件/g, "").includes("アラート"))).toEqual([]);
  });
  it("设置页的通知说明与自带检测不把通知叫「告警」", () => {
    const zh = [uiZh.settings.sections.notify.desc, ...strings(uiZh.notify.cond.builtin)];
    const ja = [uiJa.settings.sections.notify.desc, ...strings(uiJa.notify.cond.builtin)];
    expect(zh.filter((s) => s.replace(/告警条件/g, "").includes("告警"))).toEqual([]);
    expect(ja.filter((s) => s.replace(/アラート条件/g, "").includes("アラート"))).toEqual([]);
  });
});
