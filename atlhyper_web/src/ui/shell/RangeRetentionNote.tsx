"use client";

/**
 * 顶栏的时间窗开始早于最早的数据（后端给）时，在顶栏下面说清楚前面一截会是空的，以及为什么（过了保留期 / 那时还没开始收，也由后端判）。
 * 直接点预设（如「7 天」）与自定义一样提示；这一页没有块跟着顶栏走时不提示。
 * 选了 90 天、1 年来到看不了那么早的页时，写明这一页看的是哪一档；看得了更早的页由图自己写从哪一刻起有数，这里不说过了保留期。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { isLongPreset, startsBeforeEarliest } from "@/ui/hooks/useUiRange";
import { useIsRangeInUse } from "./range-use";
import { useShownRange } from "./useShownRange";
import { Icon } from "@/ui/primitives/icons";

export function RangeRetentionNote() {
  const { t } = useI18n();
  const { clusterId } = useCurrentCluster();
  const { range, longest, fellBack } = useShownRange();
  const inUse = useIsRangeInUse();
  const now = useNow(60_000);
  const freshness = useQuery(signalFreshnessQuery(clusterId)).data;
  const earliestAt = freshness?.earliestAt;
  if (!inUse) return null;
  if (fellBack) {
    return (
      <div className="banner plain" role="status">
        <Icon name="clock" />
        <span>{fill(longest ? t.ui.pops.rangeFellBackLong : t.ui.pops.rangeFellBack, { chosen: t.ui.shell.ranges[fellBack], shown: t.ui.shell.ranges[longest ?? "7d"] })}</span>
      </div>
    );
  }
  if (longest && (isLongPreset(range) || freshness?.earliestReason === "expired")) return null;
  if (!freshness || !earliestAt || !startsBeforeEarliest(range, earliestAt, now.getTime())) return null;
  return (
    <div className="banner" role="status">
      <Icon name="alert" />
      <span>{fill(t.ui.pops.rangeBeforeEarliest[freshness.earliestReason] ?? "", { time: shortDateTime(earliestAt, now) })}</span>
    </div>
  );
}
