"use client";

/**
 * 顶栏的时间窗开始早于数据还留着的最早时间（后端给）时，在顶栏下面说清楚前面一截会是空的。
 * 直接点预设（如「7 天」）与自定义一样提示；这一页没有块跟着顶栏走时不提示。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { startsBeforeRetention, useUiRangeValue } from "@/ui/hooks/useUiRange";
import { useIsRangeInUse } from "./range-use";
import { Icon } from "@/ui/primitives/icons";

export function RangeRetentionNote() {
  const { t } = useI18n();
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRangeValue();
  const inUse = useIsRangeInUse();
  const now = useNow(60_000);
  const earliestAt = useQuery(signalFreshnessQuery(clusterId)).data?.earliestAt;
  if (!inUse || !earliestAt || !startsBeforeRetention(range, earliestAt, now.getTime())) return null;
  return (
    <div className="banner" role="status">
      <Icon name="alert" />
      <span>{fill(t.ui.pops.rangeBeforeRetention, { time: shortDateTime(earliestAt, now) })}</span>
    </div>
  );
}
