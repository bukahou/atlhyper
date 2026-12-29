"use client";

/**
 * 一排数字还没有数据时：加载中画骨架；出错写「—」并说明没取到，集群还没上报时写还没有数据（不一直转圈，也不当成「没有」）。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { viewErrorCode } from "@/lib/view-error";
import { Skeleton } from "@/ui/primitives/basic";
import { Stat } from "@/ui/primitives/layout";
import { useNoTelemetry } from "./NoTelemetry";
import { useSignalStale } from "./Stale";

export function PendingStats({ labels, error }: { labels: ReactNode[]; error: unknown }) {
  const { t } = useI18n();
  const noTelemetry = useNoTelemetry();
  const stale = useSignalStale("metrics");
  const s = t.ui.states;
  const note = viewErrorCode(error) !== "no_snapshot" ? s.loadFailed : noTelemetry ? s.noTelemetryShort : (stale ?? s.noSnapshotShort);
  return (
    <>
      {labels.map((label, i) =>
        error ? <Stat key={i} label={label} value="—" note={note} /> : <Stat key={i} label={label} value={<Skeleton width="40%" />} />,
      )}
    </>
  );
}
