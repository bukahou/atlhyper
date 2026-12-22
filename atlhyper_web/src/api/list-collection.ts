/**
 * 资源列表的统一响应形状：每类列表都带这一类这一轮的采集情况（collection：状态是后端给的枚举，前端只按它显示）
 */
import type { components } from "@/types/api.gen";
import { listField } from "@/lib/unreadable";

/** 一类资源这一轮采没采到：collected 采到 / reused 沿用上次 / not_collected 没采到、没有可沿用的 */
export type ListCollection = components["schemas"]["K8sListCollection"];

/** 没采到 / 沿用的原因：no_permission / agent_silent / not_reported */
export type CollectionReason = NonNullable<ListCollection["reason"]>;

export interface CollectedList<T> {
  message: string;
  data: T[];
  total: number;
  collection: ListCollection;
}

/** 列表与这一类这一轮的采集情况（取数层解包后的形状；清单页据 collection 分「没有」「沿用上次」「没采到」） */
export interface Listed<T> {
  items: T[];
  collection: ListCollection;
}

/** 列表响应 → 清单页用的形状 */
export function listed<T>(r: CollectedList<T>): Listed<T> {
  return { items: listField(r.data), collection: r.collection };
}
