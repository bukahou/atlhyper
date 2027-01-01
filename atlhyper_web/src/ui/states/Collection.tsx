"use client";

/**
 * 资源列表这一类这一轮采没采到（后端随列表给的 collection）：沿用上次时内容变淡、上方写一句是哪一次采到的；
 * 没采到时空状态不说「没有」。各类清单（KindTable）与节点上的 Pod 表共用，判断在 collection.ts。
 */
import type { ReactNode } from "react";
import type { ListCollection } from "@/api/list-collection";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { Icon } from "@/ui/primitives/icons";
import { collectionView, countView, type CollectionView } from "./collection";

export function useCollectionView(c: ListCollection | undefined): CollectionView {
  const { t } = useI18n();
  return collectionView(c, t.ui.states.collection, (iso) => shortDateTime(iso, new Date()));
}

/** 空状态的说法：没采到时用那一句；沿用上次且为空时在原说法后补上是哪一次采到的 */
export function collectionEmpty(view: CollectionView, base: ReactNode, emptyWithNote: string): ReactNode {
  if (view.empty) return view.empty;
  if (view.note && typeof base === "string") return fill(emptyWithNote, { base, note: view.note });
  return base;
}

/** 有那一句时写在内容上方；沿用上次的内容变淡 */
export function CollectedBody({ view, children }: { view: CollectionView; children: ReactNode }) {
  if (view.note === null) return <>{children}</>;
  return (
    <div className={view.faded ? "is-stale" : undefined}>
      <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
        <Icon name="alert" />
        <span>{view.note}</span>
      </p>
      <div className={view.faded ? "stale-body" : undefined}>{children}</div>
    </div>
  );
}

/** 从某一类数出来的个数（children 是照常显示的个数）：那一类没采到时写「没采到」不写 0，沿用上次时个数变淡、旁边标「上次的」，悬停写是哪一次采到的 */
export function CollectedCount({ collection, children }: { collection: ListCollection | undefined; children: ReactNode }) {
  const { t } = useI18n();
  const v = countView(collection, t.ui.states.collection, (iso) => shortDateTime(iso, new Date()));
  if (v.missing) {
    return (
      <span className="mut2" title={v.note ?? undefined}>
        {t.ui.resources.notCollected}
      </span>
    );
  }
  if (v.reused) {
    return (
      <span className="mut2" title={v.note ?? undefined}>
        {children} {t.ui.states.collection.countReused}
      </span>
    );
  }
  return <>{children}</>;
}
