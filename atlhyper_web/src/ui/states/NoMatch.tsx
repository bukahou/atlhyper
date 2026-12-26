"use client";

/** 筛选之后一条都没有：说是筛选的缘故（⛔ 不说成「没有」），给一个清除筛选的按钮 */
import { useI18n } from "@/i18n/context";
import { Empty } from "@/ui/primitives/layout";

export function NoMatch({ onClear }: { onClear: () => void }) {
  const { t } = useI18n();
  const s = t.ui.states;
  return (
    <Empty>
      {s.noMatch}{" "}
      <button type="button" className="ed-link" onClick={onClear}>{s.clearFilters}</button>
    </Empty>
  );
}
