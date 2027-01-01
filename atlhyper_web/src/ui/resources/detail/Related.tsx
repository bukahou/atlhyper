"use client";

/**
 * 抽屉里一节关联资源（工作负载的 Pod、CronJob 的运行记录、Service 后面的 Pod、「谁在用」）：
 * 后端随详情给这一节那几类这一轮采没采到（collection）。没采到时空状态不说「没有」，沿用上次时标出是哪一次采到的；
 * 与抽屉整体相同的那句不重复（判断在 ui/states/collection.ts 的 relatedView）。
 */
import { createContext, useContext, type ReactNode } from "react";
import type { ListCollection } from "@/api/list-collection";
import { useI18n } from "@/i18n/context";
import { shortDateTime } from "@/lib/format/time";
import { CollectedBody, collectionEmpty } from "@/ui/states/Collection";
import { relatedView } from "@/ui/states/collection";

/** 抽屉整体（对象那一类）的采集情况，由 KindDetail 提供 */
export const OwnerCollection = createContext<ListCollection | undefined>(undefined);

export function Related({ collection, empty, isEmpty, children }: { collection: ListCollection; empty: string; isEmpty: boolean; children: ReactNode }) {
  const { t } = useI18n();
  const view = relatedView(collection, useContext(OwnerCollection), t.ui.states.collection, (iso) => shortDateTime(iso, new Date()));
  if (isEmpty) return <p className="sm mut2">{collectionEmpty(view, empty, t.ui.states.collection.emptyWithNote)}</p>;
  return <CollectedBody view={view}>{children}</CollectedBody>;
}
