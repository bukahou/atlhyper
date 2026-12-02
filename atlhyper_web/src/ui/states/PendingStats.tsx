"use client";

/**
 * 一排数字还没有数据时：加载中画骨架；出错写「—」并说明没取到（不一直转圈，也不当成「没有」）。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Skeleton } from "@/ui/primitives/basic";
import { Stat } from "@/ui/primitives/layout";

export function PendingStats({ labels, failed }: { labels: ReactNode[]; failed: boolean }) {
  const { t } = useI18n();
  return (
    <>
      {labels.map((label, i) =>
        failed ? <Stat key={i} label={label} value="—" note={t.ui.states.loadFailed} /> : <Stat key={i} label={label} value={<Skeleton width="40%" />} />,
      )}
    </>
  );
}
