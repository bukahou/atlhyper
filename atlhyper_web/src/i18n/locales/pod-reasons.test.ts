/**
 * 容器 / Pod 状态原因的说法只有一份：资源清单与节点详情（⌘K 也取它）、通知的「容器出问题」、设计规范页「怎么说话」都和它一致。
 */
import { describe, expect, it } from "vitest";
import { uiZh } from "./ui-zh";
import { uiJa } from "./ui-ja";
import { podReasonsJa, podReasonsZh } from "./pod-reasons";

const K8S = ["CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError"] as const;

describe("Pod 状态原因只有一份说法", () => {
  for (const [lang, ui, reasons] of [["zh", uiZh, podReasonsZh], ["ja", uiJa, podReasonsJa]] as const) {
    it(`${lang}：节点详情与资源清单用同一份`, () => {
      for (const k of K8S) expect(ui.infra.node.pods.reasons[k]).toBe(reasons[k]);
    });
    it(`${lang}：通知「容器出问题」的条件用同一份`, () => {
      for (const k of K8S) expect(ui.notify.cond.builtin.reasons[k]).toBe(reasons[k]);
    });
    it(`${lang}：设计规范页的示例用同一份`, () => {
      const rules = new Map(ui.kit.voiceRules.map(([raw, said]) => [raw, said]));
      expect(rules.get("CrashLoopBackOff")).toBe(reasons.CrashLoopBackOff);
      expect(rules.get("OOMKilled")).toBe(reasons.OOMKilled);
    });
  }

  it("中日两份的键一样", () => {
    expect(Object.keys(podReasonsJa).sort()).toEqual(Object.keys(podReasonsZh).sort());
  });
});
