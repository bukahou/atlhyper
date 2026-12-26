import { describe, expect, it } from "vitest";
import { capitalized, fill, fillCount } from "./template";

describe("fill", () => {
  it("按名字填参数，没给的占位原样保留（漏传一眼能看出来）", () => {
    expect(fill("{nodes} 个节点 · {pods} 个 Pod", { nodes: 6, pods: 64 })).toBe("6 个节点 · 64 个 Pod");
    expect(fill("要「{level}」权限", {})).toBe("要「{level}」权限");
  });
});

describe("fill 中日文与英文、数字之间的空格", () => {
  it("占位紧挨着汉字或假名、填进去的值在那一头是英文或数字时补一个空格", () => {
    expect(fill("都出在{list}。", { list: "Pod web-1" })).toBe("都出在 Pod web-1。");
    expect(fill("只看{over}的", { over: "500 毫秒以上" })).toBe("只看 500 毫秒以上的");
    expect(fill("抓一次{kind}剖析", { kind: "CPU" })).toBe("抓一次 CPU 剖析");
    expect(fill("{time}上报", { time: "10:05" })).toBe("10:05 上报");
    expect(fill("{kind}プロファイル", { kind: "CPU" })).toBe("CPU プロファイル");
  });
  it("值在那一头是汉字、模板里已有空格或标点、值为空时不动", () => {
    expect(fill("抓一次{kind}剖析", { kind: "堆内存" })).toBe("抓一次堆内存剖析");
    expect(fill("看 {service} 的链路", { service: "web" })).toBe("看 web 的链路");
    expect(fill("（{n}）、{m}：", { n: 3, m: "a" })).toBe("（3）、a：");
    expect(fill("共{x}个", { x: "" })).toBe("共个");
  });
});

describe("单复数", () => {
  it("参数是 1 用前一个词，其余用后一个；数字仍由 {n} 写", () => {
    const text = "{n} {n|Pod|Pods}";
    expect(fill(text, { n: 1 })).toBe("1 Pod");
    expect(fill(text, { n: 2 })).toBe("2 Pods");
    expect(fill(text, { n: 0 })).toBe("0 Pods");
    expect(fill(text, { n: "1" })).toBe("1 Pod");
    expect(fill(text, { n: "1.2K" })).toBe("1.2K Pods");
    expect(fill(text, { n: 1.5 })).toBe("1.5 Pods");
  });
  it("一句里几个数各按各的取词，动词也能跟着变，其中一个词可以是空的", () => {
    const text = "{n} {n|node|nodes} · {m} {m|Pod|Pods} {m|is|are} down{m|| in total}";
    expect(fill(text, { n: 1, m: 2 })).toBe("1 node · 2 Pods are down in total");
    expect(fill(text, { n: 3, m: 1 })).toBe("3 nodes · 1 Pod is down");
  });
  it("没给这个参数时原样保留（漏传一眼能看出来）", () => {
    expect(fill("{n} {n|Pod|Pods}", {})).toBe("{n} {n|Pod|Pods}");
  });
  it("单位里的数：按数取词，两边的空格由文案自己写", () => {
    expect(fillCount("{n} {n|day|days}", 1)).toBe("1 day");
    expect(fillCount("{n} {n|day|days}", 7)).toBe("7 days");
    expect(fillCount("{n}日前", 3)).toBe("3日前");
    expect(fillCount("{n} 天", 3)).toBe("3 天");
  });
});

describe("capitalized", () => {
  it("英文首字母大写，中文、日文与空的不变", () => {
    expect(["keeps crashing", "OOM killed", "反复被终止", ""].map(capitalized)).toEqual(["Keeps crashing", "OOM killed", "反复被终止", ""]);
  });
});
