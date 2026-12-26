import { describe, expect, it } from "vitest";
import { infraJa } from "@/i18n/locales/ui-infra-ja";
import { infraZh } from "@/i18n/locales/ui-infra-zh";
import { nicLine, nicTag, type Nic } from "./nic-text";

const now = new Date("2026-12-20T03:00:00Z");
/** 测试按设备时区拼时刻：只核对「这个时刻」出现在句子里 */
const local = (iso: string) => {
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
};
const nic = (over: Partial<Nic>): Nic => ({ name: "eno1", state: "steady", drops: 0, lastDropAt: null, lastDropBefore: null, countedFrom: null, ...over });
const at = "2026-12-20T00:51:00Z";
const zh = (n: Nic) => nicLine(n, 24, infraZh.nic, now);

describe("网卡断过没有的说法", () => {
  it("断过：几次、最近一次什么时候", () => {
    expect(zh(nic({ state: "dropped", drops: 2, lastDropAt: at }))).toBe(`最近 24 小时断过 2 次，最近一次 ${local(at)}`);
  });
  it("断着：从什么时候起", () => {
    expect(zh(nic({ state: "down", drops: 1, lastDropAt: at }))).toBe(`${local(at)} 断开，还没连回来；最近 24 小时断过 1 次`);
  });
  it("断着时采不到：时刻写成一段", () => {
    const before = "2026-12-20T00:56:00Z";
    expect(zh(nic({ state: "dropped", drops: 1, lastDropAt: at, lastDropBefore: before }))).toContain(`最近一次 ${local(at)} 到 ${local(before)} 之间`);
  });
  it("没断过、没连上、不知道是三种说法", () => {
    expect(zh(nic({}))).toBe("最近 24 小时没断过");
    expect(zh(nic({ state: "unlinked" }))).toBe("没连上，最近 24 小时没变过");
    expect(zh(nic({ state: "unknown" }))).toBe("断没断过不知道：没有网卡断开的数据");
  });
  it("数据盖不住整段：写从什么时候起，不说最近 24 小时", () => {
    const from = "2026-12-20T01:03:00Z";
    expect(zh(nic({ countedFrom: from }))).toBe(`${local(from)} 起没断过（更早的没有数据）`);
  });
  it("节点表的一格：断过、断着标出来，不知道不写成没断过", () => {
    expect(nicTag({ state: "dropped", drops: 2 }, infraZh.nic)).toEqual({ text: "断过 2 次", warn: true });
    expect(nicTag({ state: "down", drops: 1 }, infraZh.nic)).toEqual({ text: "断着", warn: true });
    expect(nicTag({ state: "steady", drops: 0 }, infraZh.nic)).toEqual({ text: "没断过", warn: false });
    expect(nicTag({ state: "unknown", drops: 0 }, infraZh.nic)).toEqual({ text: "不知道", warn: false });
    expect(nicTag(undefined, infraZh.nic)).toEqual({ text: "不知道", warn: false }); // 旧版主控不给这个字段
  });
  it("日文没有漏填的占位", () => {
    for (const state of ["dropped", "down", "steady", "unlinked", "unknown"] as const) {
      const n = nic({ state, drops: 2, lastDropAt: at, lastDropBefore: at, countedFrom: at });
      expect(nicLine(n, 24, infraJa.nic, now)).not.toMatch(/[{}]/);
      expect(nicTag(n, infraJa.nic).text).not.toMatch(/[{}]/);
    }
  });
});
