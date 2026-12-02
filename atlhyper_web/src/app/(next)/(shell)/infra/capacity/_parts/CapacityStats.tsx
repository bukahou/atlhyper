"use client";

/**
 * 顶上四个数：最先用完（几天后、是谁）、内存已申请、多申请的内存、申请不够的。数都是后端算好的。
 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { forecastLabel } from "@/ui/capacity/capacity-text";
import { Skeleton } from "@/ui/primitives/basic";
import { Stat } from "@/ui/primitives/layout";

export function CapacityStats({ list }: { list: CapacityForecastList | undefined }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const st = s.stats;
  if (!list) {
    const loading = <Skeleton width="40%" />;
    return (
      <>
        <Stat label={st.first} value={loading} />
        <Stat label={st.requested} value={loading} />
        <Stat label={st.over} value={loading} />
        <Stat label={st.under} value={loading} />
      </>
    );
  }
  const sum = list.summary;
  const firstItem = sum.first ? list.items.find((it) => it.key === sum.first!.key) : undefined;
  const firstName = firstItem ? forecastLabel(firstItem, s) : undefined;
  const firstAlready = firstItem?.eta.state === "already";

  return (
    <>
      {sum.first && firstItem ? (
        firstAlready ? (
          <Stat label={st.first} value={st.firstAlready} note={firstName} tone="crit" />
        ) : (
          <Stat label={st.first} value={Math.max(1, Math.round(sum.first.days))} unit={st.firstUnit} note={firstName} tone={firstItem.tone === "crit" ? "crit" : firstItem.tone === "warn" ? "warn" : undefined} />
        )
      ) : (
        <Stat label={st.first} value={list.computedAt ? st.firstNone : "—"} note={list.computedAt ? st.firstNoneNote : st.noData} />
      )}
      <Stat
        label={st.requested}
        value={sum.requestedPct === null ? "—" : Math.round(sum.requestedPct)}
        unit={sum.requestedPct === null ? undefined : "%"}
        note={sum.requestedPct === null ? st.noData : fill(st.requestedNote, { total: formatBytes(sum.allocatableBytes, 0), used: formatBytes(sum.requestedBytes, 0) })}
      />
      <Stat
        label={st.over}
        value={sum.overRequested.services > 0 ? formatBytes(sum.overRequested.bytes, 1) : "0"}
        note={sum.overRequested.services > 0 ? fill(st.overNote, { n: sum.overRequested.services }) : st.overNone}
      />
      <Stat
        label={st.under}
        value={sum.underRequested.count}
        unit={st.underUnit}
        note={sum.underRequested.count > 0 ? sum.underRequested.items.map((w) => w.name).join(" · ") : st.underNone}
        tone={sum.underRequested.count > 0 ? "warn" : undefined}
      />
    </>
  );
}
