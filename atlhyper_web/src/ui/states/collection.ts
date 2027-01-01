/**
 * 资源列表这一类这一轮采没采到 → 页面上怎么说（各类清单、节点上的 Pod 表共用）。
 * 只看后端给的 collection.state / reason（枚举），⛔ 不从说法或数量里猜。
 */
import type { ListCollection } from "@/api/list-collection";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/lib/format/template";

export type CollectionTexts = UiTranslations["states"]["collection"];

export interface CollectionView {
  /** 列表照常显示时写在上方的一句（沿用上次 / 没采到）；这一轮采到时为 null */
  note: string | null;
  /** 列表为空时代替「没有…」的那句（没采到时）；为 null 用清单自己的空状态 */
  empty: string | null;
  /** 内容是上次采到的：变淡（与「数据旧了」同一个样式） */
  faded: boolean;
}

const COLLECTED: CollectionView = { note: null, empty: null, faded: false };

/** time：把 RFC 3339 的时刻按设备时区写成短格式 */
export function collectionView(c: ListCollection | undefined, s: CollectionTexts, time: (iso: string) => string): CollectionView {
  if (!c || c.state === "collected") return COLLECTED;
  const withReason = (base: string) => (c.reason ? fill(s.withReason, { base, reason: s.reasons[c.reason] }) : base);
  if (c.state === "reused") {
    const base = c.lastSuccessAt ? fill(s.reused, { time: time(c.lastSuccessAt) }) : s.reusedUnknown;
    return { note: withReason(base), empty: null, faded: true };
  }
  const text = withReason(c.lastSuccessAt ? fill(s.missingSince, { time: time(c.lastSuccessAt) }) : s.missing);
  return { note: text, empty: text, faded: false };
}

/** 从某一类数出来的个数（命名空间里的 Pod 数等）怎么标：没采到时不显示 0，沿用时标「上次的」；note 是悬停的那句 */
export interface CountView {
  missing: boolean;
  reused: boolean;
  note: string | null;
}

export function countView(c: ListCollection | undefined, s: CollectionTexts, time: (iso: string) => string): CountView {
  return { missing: c?.state === "not_collected", reused: c?.state === "reused", note: collectionView(c, s, time).note };
}

/** 详情找不到对象、而这一类这一轮没采到（404 not_collected，沿用的上一轮里也没有或已留空）：不说对象不在了 */
export function detailMissingText(c: ListCollection, s: CollectionTexts, time: (iso: string) => string): string {
  const base = c.lastSuccessAt ? fill(s.detailMissingSince, { time: time(c.lastSuccessAt) }) : s.detailMissing;
  return c.reason ? fill(s.withReason, { base, reason: s.reasons[c.reason] }) : base;
}

/**
 * 详情里一节关联资源（工作负载的 Pod、「谁在用」等）这一轮采没采到：后端随详情给这一节的 collection（那几类里最差的一类）。
 * 判断与清单相同；与抽屉整体的 collection 完全一样时（如 Agent 太久没上报）上方那句已经说过，这一节不再重复、也不再变淡，
 * 但空的时候仍不说「没有」。
 */
export function relatedView(section: ListCollection | undefined, owner: ListCollection | undefined, s: CollectionTexts, time: (iso: string) => string): CollectionView {
  const v = collectionView(section, s, time);
  const same = !!section && !!owner && section.state === owner.state && section.lastSuccessAt === owner.lastSuccessAt && section.reason === owner.reason;
  return same ? { note: null, empty: v.empty, faded: false } : v;
}
