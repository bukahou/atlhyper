import { describe, expect, it } from "vitest";
import { glanceZh } from "@/i18n/locales/ui-glance-zh";
import { plansWaitingText } from "./waiting-text";

const c = glanceZh.todo;
const plans = (...edits: ("" | "git" | "hpa")[]) => edits.map((manualEdit) => ({ manualEdit }));

describe("plansWaitingText", () => {
  it("批准了就会执行的说等你批准；要去别处改的说去哪改", () => {
    expect(plansWaitingText(plans(""), c)).toBe("有一个方案等你批准");
    expect(plansWaitingText(plans("git"), c)).toBe("有一个方案要你去 git 里改");
    expect(plansWaitingText(plans("hpa"), c)).toBe("有一个方案要你去改 HPA");
    expect(plansWaitingText(plans("git", "git"), c)).toBe("有 2 个方案要你去 git 里改");
    expect(plansWaitingText(plans("", ""), c)).toBe("有 2 个方案等你批准");
  });

  it("要做的不一样时不说成都等批准；一份都没有时不说", () => {
    expect(plansWaitingText(plans("git", ""), c)).toBe("有 2 个方案等你处理");
    expect(plansWaitingText([], c)).toBe("");
  });
});
