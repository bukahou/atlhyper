"use client";

/**
 * 顶上四个数：最先用完（几天后、是谁）、内存已申请、多申请的内存、申请不够的。数都是后端算好的；
 * 后两项在还没有够久的实际用量（compared = 0）时写「还比不了」：在采了、只是不够久的照实写。
 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { forecastLabel } from "@/ui/capacity/capacity-text";
import { Stat } from "@/ui/primitives/layout";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { PendingStats } from "@/ui/states/PendingStats";

export function CapacityStats({ list, error }: { list: CapacityForecastList | undefined; error?: unknown }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const st = s.stats;
  const noTelemetry = useNoTelemetry();
  if (!list) return <PendingStats labels={[st.first, st.requested, st.over, st.under]} error={error} />;
  const sum = list.summary;
  const notComparable = noTelemetry ? t.ui.states.noTelemetryShort : sum.tooShort > 0 ? fill(st.tooShortNote, { hours: list.params.minUsageHours }) : st.notComparableNote;
  const firstItem = sum.first ? list.items.find((it) => it.key === sum.first!.key) : undefined;
  const firstName = firstItem ? forecastLabel(firstItem, s) : undefined;
  const firstAlready = firstItem?.eta.state === "already";

  const firstDays = Math.max(1, Math.round(sum.first?.days ?? 0));
  return (
    <>
      {sum.first && firstItem ? (
        firstAlready ? (
          <Stat label={st.first} value={st.firstAlready} note={firstName} tone="crit" />
        ) : (
          <Stat label={st.first} value={firstDays} unit={fill(st.firstUnit, { n: firstDays })} note={firstName} tone={firstItem.tone === "crit" ? "crit" : firstItem.tone === "warn" ? "warn" : undefined} />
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
      {sum.compared === 0 ? (
        // 还没有够久的实际用量：两项都是「还比不了」，不是「没有」
        <>
          <Stat label={st.over} value={st.notComparable} note={notComparable} />
          <Stat label={st.under} value={st.notComparable} note={notComparable} />
        </>
      ) : (
        <>
          <Stat
            label={st.over}
            value={sum.overRequested.services > 0 ? formatBytes(sum.overRequested.bytes, 1) : "0"}
            note={sum.overRequested.services > 0 ? fill(st.overNote, { n: sum.overRequested.services }) : st.overNone}
          />
          <Stat
            label={st.under}
            value={sum.underRequested.count}
            unit={st.underUnit}
            note={sum.underRequested.count > 0 ? fill(st.underNote, { names: sum.underRequested.items.map((w) => w.label).join(st.nameSeparator) }) : st.underNone}
            tone={sum.underRequested.count > 0 ? "warn" : undefined}
          />
        </>
      )}
    </>
  );
}
