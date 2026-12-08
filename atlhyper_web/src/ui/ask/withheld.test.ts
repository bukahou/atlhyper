import { describe, expect, it } from "vitest";
import { askJa } from "@/i18n/locales/ui-ask-ja";
import { askZh } from "@/i18n/locales/ui-ask-zh";
import { withheldText, withheldViewHref } from "./withheld";

describe("withheldText", () => {
  it("按原因与数据类别出一句话；类别为空时说「这一步的结果」", () => {
    expect(withheldText(askZh.withheld, { reason: "sensitivity", label: "container_logs" })).toBe("容器日志的正文不保存，只记下读了什么");
    expect(withheldText(askZh.withheld, { reason: "permission", label: "logs", permission: "logs.read" })).toBe("你现在的权限看不到日志正文");
    expect(withheldText(askZh.withheld, { reason: "expired", label: "traces", retentionDays: 30 })).toBe("链路已过保留期（30 天），只留下查了什么");
    expect(withheldText(askZh.withheld, { reason: "permission", label: "" })).toBe("你现在的权限看不到这一步的结果");
    expect(withheldText(askJa.withheld, { reason: "sensitivity", label: "configmap_data" })).toBe("ConfigMap の内容は本文を保存せず、何を読んだかだけを記録しています");
  });

  it("不交给 AI：与旧的「不保存」分开说；有对象时给资源页的地址（对象由后端给）", () => {
    const w = { reason: "ceiling" as const, label: "container_logs" as const, viewAt: { kind: "pod", namespace: "shop", name: "web-1" } };
    expect(withheldText(askZh.withheld, w)).toBe("容器日志不交给 AI");
    expect(withheldText(askJa.withheld, { reason: "ceiling", label: "configmap_data" })).toBe("ConfigMap の内容は AI に渡しません");
    expect(withheldViewHref(w)).toBe("/infra/resources/pod?open=shop%2Fweb-1");
    expect(withheldViewHref({ reason: "ceiling", label: "configmap_data" })).toBeNull();
    expect(askZh.withheld.viewAt).toBeTruthy();
    expect(askJa.withheld.viewAt).toBeTruthy();
  });

  it("后端的每个类别都有中日文", () => {
    for (const label of ["", "container_logs", "configmap_data", "logs", "traces", "workload_object", "code"]) {
      expect(askZh.withheld.dataLabel[label]).toBeTruthy();
      expect(askJa.withheld.dataLabel[label]).toBeTruthy();
    }
  });
});
