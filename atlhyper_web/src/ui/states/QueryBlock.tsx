"use client";

/**
 * 一块数据的各种状态（前端设计文档「四态」）：没接入集群 / 连不上 / 没权限 / 加载中 / 出错 / 没有数据 / 刷新失败。
 * 判定顺序沿用旧界面的 resolveViewState（同一份规则），只换成新样式，并在前面加上「没权限」。
 */
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useConnectionStore } from "@/store/connectionStore";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { resolveViewState } from "@/lib/query-view-state";
import type { Permission } from "@/types/auth";
import type { EnvironmentPage } from "@/types/environment";
import type { FreshnessSignal } from "@/types/observe";
import { MissingReason } from "@/ui/environment/MissingReason";
import { fill } from "@/lib/format/template";
import type { UiRange } from "@/ui/hooks/useUiRange";
import { Icon } from "@/ui/primitives/icons";
import { Empty } from "@/ui/primitives/layout";
import { BlockBoundary } from "./BlockBoundary";
import { Locked } from "./Locked";
import { ConnectionLost, momentText } from "./Connection";
import { LoadFailed, useFailureReason } from "./LoadFailed";
import { LoadingLines } from "./LoadingLines";
import { NoMatch } from "./NoMatch";
import { NoTelemetry, useNoTelemetry } from "./NoTelemetry";
import { StaleMark, useSignalNever, useSignalStale } from "./Stale";
import { NoCluster } from "./NoCluster";

/** 这几路从来没有过数据时，后端（环境体检）说得出是为什么、怎么开 */
const REASON_PAGE: Partial<Record<FreshnessSignal, EnvironmentPage>> = { slo: "slo", logs: "logs", traces: "services" };

interface QueryBlockProps<T> {
  query: UseQueryResult<T>;
  /** 这一块要的权限；主体没有时显示锁（查询本身也应以同样的条件 enabled） */
  need?: Permission;
  requireCluster?: boolean;
  isEmpty?: (data: T) => boolean;
  empty?: ReactNode;
  /** 现在筛着、为空可能是筛选的缘故时给：说按现在的筛选没有，并给「清除筛选」 */
  onClearFilters?: () => void;
  /** 这一块的数据来自哪个信号：后端判它断了（stale）时内容变淡并标「数据旧了 · 最后的时间」 */
  signal?: FreshnessSignal;
  /** 加载中时的骨架行数 */
  skeletonLines?: number;
  /** 这一块查的是顶栏选的这段时间：等久了说在查多长的一段 */
  range?: UiRange;
  children: (data: T) => ReactNode;
}

export function QueryBlock<T>(props: QueryBlockProps<T>) {
  return (
    <BlockBoundary>
      <QueryStates {...props} />
    </BlockBoundary>
  );
}

function QueryStates<T>({ query, need, requireCluster = false, isEmpty, empty, onClearFilters, signal, skeletonLines = 3, range, children }: QueryBlockProps<T>) {
  const { t } = useI18n();
  const can = useCan();
  const { hasCluster, listLoaded, listFailed } = useCurrentCluster();
  const down = useConnectionStore((st) => st.down);
  const reason = useFailureReason(query.error);
  const never = useSignalNever(signal);
  const stale = useSignalStale(signal);
  const noTelemetry = useNoTelemetry() && signal !== undefined && signal !== "k8s";
  if (need && !can(need)) return <div className="card-bd"><Locked need={need} /></div>;

  const data = query.data;
  const hasData = data !== undefined;
  const state = resolveViewState({
    requireCluster,
    clusterListLoaded: listLoaded,
    clusterListFailed: listFailed,
    hasCluster,
    hasData,
    isEmpty: hasData && isEmpty !== undefined && isEmpty(data),
    isPending: query.isPending,
    isError: query.isError,
    isRefetchError: query.isRefetchError,
  });
  const s = t.ui.states;

  if (state === "no-cluster") return <div className="card-bd"><NoCluster /></div>;
  if (state === "cluster-unknown") return <div className="card-bd"><ConnectionLost title={s.connection.clusterUnknown} /></div>;
  // 没有装遥测：节点的 CPU、内存照样有（metrics-server），有内容就照常画；别的信号一律写没有装
  if (noTelemetry && (signal !== "metrics" || state === "error" || state === "empty")) return <NoTelemetry />;
  if (state === "error") return <LoadFailed query={query} />;
  if (state === "loading" || data === undefined) {
    return <LoadingLines lines={skeletonLines} range={range} />;
  }
  if (state === "empty" && onClearFilters) return <NoMatch onClear={onClearFilters} />;
  // 这个来源从来没有过数据：说怎么才会有，不说成「这段时间没有」；断了的说断了，不说成没有、都正常
  if (state === "empty" && signal && never) {
    const page = REASON_PAGE[signal];
    const generic = <Empty>{s.never[signal]}</Empty>;
    return page ? <MissingReason page={page} otherwise={generic} /> : generic;
  }
  if (state === "empty") return <Empty>{stale ?? empty}</Empty>;
  return (
    <>
      {/* 断着时由顶上那一条统一说数据停在几点，不在每一块各写一遍 */}
      {state === "stale" && !down && (
        <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
          <Icon name="alert" />
          <span>{fill(s.refreshFailed, { time: momentText(query.dataUpdatedAt) })}{reason ? `${t.ui.join.colon}${reason}` : ""}</span>
        </p>
      )}
      <StaleMark signal={signal}>{children(data)}</StaleMark>
    </>
  );
}
