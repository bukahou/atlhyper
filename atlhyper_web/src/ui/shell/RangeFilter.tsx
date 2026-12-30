"use client";

/**
 * 窄屏的时间范围：顶栏放不下那一排时，它是「筛选」里的第一组，现在选的写在「筛选」按钮旁边。
 * 页面有自己的筛选时放在那一行里（FilterBar 登记自己在场）；没有的页由外壳出一行（NarrowRangeBar）。宽屏都不显示（样式里收起）。
 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UI_RANGE_PRESETS, useUiRangeValue } from "@/ui/hooks/useUiRange";
import { PopoverButton } from "@/ui/overlays/Popover";
import { Chip } from "@/ui/primitives/basic";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { RangePop } from "./pops";
import { useHasFilterBar, useIsEnvInUse, useIsRangeInUse } from "./range-use";

/** 现在选的范围，写成「时间：24 小时」；点它展开筛选 */
export function RangeChip({ onClick }: { onClick: () => void }) {
  const { t } = useI18n();
  const s = t.ui.shell;
  const now = useNow(60_000);
  const [range] = useUiRangeValue();
  const value = range.kind === "preset" ? s.ranges[range.preset] : fill(s.rangeCustomValue, { from: shortDateTime(range.from, now), to: shortDateTime(range.to, now) });
  return (
    <Chip on onClick={onClick}>
      {fill(t.ui.states.filterChip, { label: s.range, value })}
    </Chip>
  );
}

export function RangeGroup() {
  const { t } = useI18n();
  const s = t.ui.shell;
  const [range, setRange] = useUiRangeValue();
  return (
    <div className="fgroup narrow-only" role="group" aria-label={s.range}>
      <span>{s.range}</span>
      {UI_RANGE_PRESETS.map((p) => (
        <Chip key={p} on={range.kind === "preset" && range.preset === p} onClick={() => setRange(p)}>
          {s.ranges[p]}
        </Chip>
      ))}
      <PopoverButton className={`chip${range.kind === "custom" ? " on" : ""}`} content={(close, anchor) => <RangePop anchor={anchor} onClose={close} />}>
        {s.rangeCustom}
      </PopoverButton>
    </div>
  );
}

/** 这一页跟着顶栏的时间、环境走、但没有自己的筛选：窄屏在页面顶上出一行只有时间的筛选 */
export function NarrowRangeBar() {
  const inUse = [useIsRangeInUse(), useIsEnvInUse()].some(Boolean);
  const hasBar = useHasFilterBar();
  if (!inUse || hasBar) return null;
  return <FilterBar groups={[]} className="narrow-only fbar-shell" ofShell />;
}
