import { describe, expect, it } from "vitest";
import { platformZh } from "@/i18n/locales/ui-platform-zh";
import type { PlatformPhrase } from "@/types/platform";
import { platformText } from "./row-text";

const units = { ms: "{n} 毫秒", s: "{n} 秒" };
const now = new Date("2026-01-02T00:00:00Z");
const text = (code: string, params: Record<string, unknown>) => platformText({ code, params } as PlatformPhrase, platformZh, units, now);

describe("集群底层的一行写成话", () => {
  it("毫秒、时刻、说不出是哪台都写成人看的", () => {
    expect(text("platform.disk.slow", { node: "node-1", device: "sda", measure: "flush", ms: 7798 })).toBe("node-1 的 sda 刷写平均要 7.8 秒");
    expect(text("platform.disk.ok", { node: "node-1", device: "sda", measure: "write", ms: 0.43 })).toBe("最慢的是 node-1 的 sda，写入平均 <1 毫秒");
    expect(text("platform.etcd.failed", { node: "" })).toBe("控制面 上的 API server 说 etcd 没答");
    expect(text("platform.network.isolated", { from: "" })).toBe("Agent 那台 和其他节点之间不通（Agent 在这台上）");
    expect(text("platform.dns.never_answered", { since: "2026-01-01T03:00:00Z" })).toMatch(/^从 01-0\d \d\d:00 Agent 启动起/);
  });

  it("丢包的原因写成人看的；没有叫法的照原样", () => {
    const params = { node: "node-2", minutes: 10, count: 57, usual: 12 };
    expect(text("platform.drops.new", { ...params, reason: "policy_denied" })).toBe("node-2 开始丢包：被网络策略拒绝，最近 10 分钟 57 个，平时几乎没有");
    expect(text("platform.drops.more", { ...params, reason: "FIB_LOOKUP_FAILED" })).toBe("node-2 丢包比平时多：FIB_LOOKUP_FAILED，最近 10 分钟 57 个，平时多在 12 个以内");
  });

  it("后端比页面新、代码不认识：给空串，不露代码", () => {
    expect(text("platform.future.thing", {})).toBe("");
  });
});
