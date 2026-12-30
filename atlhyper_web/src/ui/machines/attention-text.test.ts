import { describe, expect, it } from "vitest";
import type { MachineDetail } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { attentionText } from "./attention-text";

const detail = (over: object): MachineDetail => ({ machine: { state: "ok" }, scripts: [], containers: [], ...over }) as unknown as MachineDetail;
const script = (name: string, over: object = {}) => ({ name, state: "ok", quiet: false, exitCode: null, ...over });

describe("机器上现在要看的几样", () => {
  const t = getTranslations("zh");
  it("失败的、没跑的、停了的各写一句，好好的不提", () => {
    const d = detail({
      scripts: [script("fine"), script("sync-orders", { state: "late" }), script("nightly-report", { state: "failed", exitCode: 1 })],
      containers: [{ name: "shop-web", alerting: false }, { name: "shop-worker", alerting: true }],
    });
    expect(attentionText(d, t)).toBe("脚本 nightly-report 失败了（退出码 1）、脚本 sync-orders 该跑没跑、容器 shop-worker 停了");
  });
  it("太多时只写前三样", () => {
    const d = detail({ scripts: ["a", "b", "c", "d", "e"].map((name) => script(name, { state: "failed" })) });
    expect(attentionText(d, t)).toBe("脚本 a 失败了、脚本 b 失败了、脚本 c 失败了、还有 2 样");
  });
  it("让它不提醒的、没有声音的机器上的不提", () => {
    expect(attentionText(detail({ scripts: [script("a", { state: "failed", quiet: true })] }), t)).toBe("");
    expect(attentionText(detail({ machine: { state: "silent" }, scripts: [script("a", { state: "failed" })] }), t)).toBe("");
    expect(attentionText(undefined, t)).toBe("");
  });
});
