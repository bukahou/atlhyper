"use client";

/**
 * SLO 顶上的四个数：达标几个 / 一共几个、平均可用性、预算最紧的入口、最慢的入口（都由后端给）。
 */
import type { SLOSummary } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Stat } from "@/ui/primitives/layout";
import { PendingStats } from "@/ui/states/PendingStats";
import { budgetLeft } from "@/ui/slo/budget";

export function SloStats({ summary, failed = false }: { summary?: SLOSummary; failed?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.slo.stats;
  if (!summary) return <PendingStats labels={[s.passing, s.avg, s.tightest, s.slowest]} failed={failed} />;
  const units = t.ui.services.units;
  const total = summary?.total ?? summary?.totalDomains ?? 0;
  // 分母只算这段时间有请求的入口；没有请求的另外说
  const judged = total - (summary.noData ?? 0);
  const passing = summary?.passing;
  const slowest = summary?.slowest ? msText(summary.slowest.value, units).split(" ") : null;
  const tightest = summary.tightestBudget ? budgetLeft(summary.tightestBudget.value, t.ui.slo.budgetExhausted) : null;
  return (
    <>
      <Stat
        label={s.passing}
        value={passing === undefined ? s.none : String(passing)}
        unit={`/ ${judged}`}
        note={summary.noData > 0 ? fill(s.passingNoteQuiet, { total, n: summary.noData }) : fill(s.passingNote, { total })}
        tone={passing !== undefined && passing < judged ? "warn" : undefined}
      />
      <Stat label={s.avg} value={summary.avgAvailability === null ? s.none : String(Number(summary.avgAvailability.toFixed(2)))} unit={summary.avgAvailability === null ? "" : "%"} />
      <Stat label={s.tightest} value={tightest ? tightest.value : s.none} unit={tightest ? tightest.unit : ""} note={summary?.tightestBudget?.host ?? ""} />
      <Stat label={s.slowest} value={slowest ? slowest[0] : s.none} unit={slowest ? slowest.slice(1).join(" ") : ""} note={summary?.slowest ? fill(s.p95Of, { host: summary.slowest.host }) : ""} />
    </>
  );
}
