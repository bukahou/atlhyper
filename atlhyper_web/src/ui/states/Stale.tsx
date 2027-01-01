"use client";

/**
 * 「数据旧了」（U3）：一块数据来自哪个信号，后端判它断了（新鲜度 stale）时内容变淡并标出最后的时间。
 * 判定只在后端（阈值不在前端）；与顶栏「数据有多新」同一份查询（同一个键，走缓存）。QueryBlock、ChartCard、总览四个数共用。
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import type { FreshnessSignal } from "@/types/observe";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { Icon } from "@/ui/primitives/icons";

/** 这个信号在后端的新鲜度；没传信号、还没取到时为 undefined */
function useSignalFreshness(signal?: FreshnessSignal) {
  const { clusterId } = useCurrentCluster();
  const fresh = useQuery({ ...signalFreshnessQuery(clusterId), enabled: signal !== undefined && clusterId !== "" });
  return signal ? fresh.data?.signals.find((x) => x.signal === signal) : undefined;
}

/** 这个信号从来没有过数据（刚接上、或没接入） */
export function useSignalNever(signal?: FreshnessSignal): boolean {
  return useSignalFreshness(signal)?.status === "absent";
}

/** 这个信号断了时给那句「数据旧了 · 最后是…」，不知道最后是什么时候的（存储还没就绪）写连不上数据源；没断、没传信号、还没取到时为 null */
export function useSignalStale(signal?: FreshnessSignal): string | null {
  const { t } = useI18n();
  const sig = useSignalFreshness(signal);
  if (sig?.status !== "stale") return null;
  return sig.lastDataAt ? fill(t.ui.states.stale, { time: shortDateTime(sig.lastDataAt, new Date()) }) : t.observeFailure.unavailable;
}

/** 断了时在内容上方写一句，内容变淡；没断照常显示 */
export function StaleMark({ signal, children }: { signal?: FreshnessSignal; children: ReactNode }) {
  const note = useSignalStale(signal);
  if (note === null) return <>{children}</>;
  return (
    <div className="is-stale">
      <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
        <Icon name="alert" />
        <span>{note}</span>
      </p>
      <div className="stale-body">{children}</div>
    </div>
  );
}
