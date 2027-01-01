import { describe, expect, it } from "vitest";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import type { ListCollection } from "@/api/list-collection";
import { fill } from "@/lib/format/template";
import { collectionView, countView, detailMissingText, relatedView } from "./collection";

const s = uiZh.states.collection;
const time = (iso: string) => `T(${iso})`;
const at = "2026-01-02T03:04:05Z";
const of = (c: Partial<ListCollection>): ListCollection => ({ state: "collected", lastSuccessAt: null, reason: null, ...c });

describe("资源列表这一类这一轮采没采到（只看后端给的枚举）", () => {
  it("这一轮采到：不加说明，空的时候照常说「没有」", () => {
    expect(collectionView(of({ lastSuccessAt: at }), s, time)).toEqual({ note: null, empty: null, faded: false });
  });

  it("还没取到采集情况（加载中、旧接口）：按采到处理，不凭空说没采到", () => {
    expect(collectionView(undefined, s, time)).toEqual({ note: null, empty: null, faded: false });
  });

  it("沿用上次：照常显示，标出是哪一次采到的、这一轮没采到；内容变淡", () => {
    const v = collectionView(of({ state: "reused", lastSuccessAt: at }), s, time);
    expect(v.note).toContain(`T(${at})`);
    expect(v.empty).toBeNull();
    expect(v.faded).toBe(true);
  });

  it("没采到、没有可沿用的：空的时候不说「没有」，说这一轮没采到，带上次采到的时刻", () => {
    const v = collectionView(of({ state: "not_collected", lastSuccessAt: at }), s, time);
    expect(v.empty).not.toBeNull();
    expect(v.empty).toContain(`T(${at})`);
    expect(v.empty).not.toBe(uiZh.resources.empty);
  });

  it("没采到、从没采到过：只说这一轮没采到", () => {
    expect(collectionView(of({ state: "not_collected" }), s, time).empty).toBe(s.missing);
  });

  it("知道原因时带上原因（没权限 / Agent 太久没上报 / 不报这一类）", () => {
    for (const reason of ["no_permission", "agent_silent", "not_reported"] as const) {
      const missing = collectionView(of({ state: "not_collected", reason }), s, time);
      expect(missing.empty).toContain(s.reasons[reason]);
      const reused = collectionView(of({ state: "reused", lastSuccessAt: at, reason }), s, time);
      expect(reused.note).toContain(s.reasons[reason]);
    }
  });

  it("中日文都有每个原因的说法", () => {
    for (const reason of ["no_permission", "agent_silent", "not_reported"] as const) {
      expect(uiZh.states.collection.reasons[reason]).toBeTruthy();
      expect(uiJa.states.collection.reasons[reason]).toBeTruthy();
    }
  });
});

describe("详情找不到对象、而这一类这一轮没采到（404 not_collected）", () => {
  it("带最后一次采到的时刻，不说对象不在了", () => {
    const text = detailMissingText(of({ state: "not_collected", lastSuccessAt: at }), s, time);
    expect(text).toBe(fill(s.detailMissingSince, { time: `T(${at})` }));
    expect(text).not.toContain(uiZh.resources.detail.gone);
  });

  it("从没采到过：只说这一轮没采到这一类", () => {
    expect(detailMissingText(of({ state: "not_collected" }), s, time)).toBe(s.detailMissing);
  });

  it("沿用上次、里面没有这个对象：同样不说对象不在了，时刻是沿用的那一次", () => {
    expect(detailMissingText(of({ state: "reused", lastSuccessAt: at }), s, time)).toBe(fill(s.detailMissingSince, { time: `T(${at})` }));
  });

  it("知道原因时带上原因", () => {
    const text = detailMissingText(of({ state: "reused", lastSuccessAt: at, reason: "agent_silent" }), s, time);
    expect(text).toContain(s.reasons.agent_silent);
  });

  it("中日文都有详情的两句", () => {
    for (const k of ["detailMissing", "detailMissingSince"] as const) {
      expect(uiZh.states.collection[k]).toBeTruthy();
      expect(uiJa.states.collection[k]).toBeTruthy();
    }
    expect(uiJa.states.collection.detailMissingSince).toContain("{time}");
  });
});

describe("从某一类数出来的个数（命名空间里的 Pod 数等）：按那一类这一轮采没采到标", () => {
  it("采到或还没取到：照常显示个数，不标（阳性对照）", () => {
    expect(countView(of({ lastSuccessAt: at }), s, time)).toEqual({ missing: false, reused: false, note: null });
    expect(countView(undefined, s, time)).toEqual({ missing: false, reused: false, note: null });
  });

  it("没采到：不把 0 当成没有", () => {
    const v = countView(of({ state: "not_collected", lastSuccessAt: at }), s, time);
    expect(v.missing).toBe(true);
    expect(v.note).toContain(`T(${at})`);
  });

  it("沿用上次：标「上次的」，悬停写是哪一次采到的", () => {
    const v = countView(of({ state: "reused", lastSuccessAt: at }), s, time);
    expect(v).toMatchObject({ missing: false, reused: true });
    expect(v.note).toContain(`T(${at})`);
  });

  it("中日文都有「上次的」", () => {
    expect(uiZh.states.collection.countReused).toBeTruthy();
    expect(uiJa.states.collection.countReused).toBeTruthy();
  });
});

describe("详情里一节关联资源这一轮采没采到（后端随详情给这一节的 collection）", () => {
  const owner = of({ lastSuccessAt: at });

  it("这一节没采到：空的时候说这一轮没采到，不说「现在没有」", () => {
    const v = relatedView(of({ state: "not_collected", lastSuccessAt: at }), owner, s, time);
    expect(v.empty).not.toBeNull();
    expect(v.empty).toContain(`T(${at})`);
    expect(v.note).toBe(v.empty);
  });

  it("对照：这一节采到了、确实没有：照常用这一节自己的「没有」", () => {
    expect(relatedView(of({ lastSuccessAt: at }), owner, s, time)).toEqual({ note: null, empty: null, faded: false });
  });

  it("这一节沿用上次、对象本身是这一轮采到的：标出是哪一次采到的，内容变淡", () => {
    const v = relatedView(of({ state: "reused", lastSuccessAt: at }), owner, s, time);
    expect(v.note).toContain(`T(${at})`);
    expect(v.faded).toBe(true);
  });

  it("与抽屉整体的采集情况完全一样（Agent 太久没上报）：上方已经说过，这一节不重复、不再变淡", () => {
    const silent = of({ state: "reused", lastSuccessAt: at, reason: "agent_silent" });
    expect(relatedView(silent, silent, s, time)).toEqual({ note: null, empty: null, faded: false });
  });

  it("与抽屉整体相同但都是没采到：空的时候仍不说「没有」", () => {
    const missing = of({ state: "not_collected", lastSuccessAt: at });
    const v = relatedView(missing, missing, s, time);
    expect(v.note).toBeNull();
    expect(v.empty).toContain(`T(${at})`);
  });

  it("旧接口没有这一节的 collection：按采到处理", () => {
    expect(relatedView(undefined, owner, s, time)).toEqual({ note: null, empty: null, faded: false });
  });
});
