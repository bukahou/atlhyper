"use client";

/**
 * 一块数据的各种状态（前端设计文档「四态」）：没接入集群 / 没权限 / 加载中 / 出错 / 没有数据 / 刷新失败。
 * 判定顺序沿用旧界面的 resolveViewState（同一份规则），只换成新样式，并在前面加上「没权限」。
 */
import type { ReactNode } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { resolveViewState } from "@/lib/query-view-state";
import { observeFailureReason } from "@/lib/observe-failure";
import { viewErrorCode } from "@/lib/view-error";
import type { Permission } from "@/types/auth";
import type { FreshnessSignal } from "@/types/observe";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { shortDateTime } from "@/ui/format/time";
import { Icon } from "@/ui/primitives/icons";
import { Btn, Skeleton } from "@/ui/primitives/basic";
import { Empty } from "@/ui/primitives/layout";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { Locked } from "./Locked";

interface QueryBlockProps<T> {
  query: UseQueryResult<T>;
  /** 这一块要的权限；主体没有时显示锁（查询本身也应以同样的条件 enabled） */
  need?: Permission;
  requireCluster?: boolean;
  isEmpty?: (data: T) => boolean;
  empty?: ReactNode;
  /** 这一块的数据来自哪个信号：后端判它断了（stale）时内容变淡并标「数据旧了 · 最后的时间」 */
  signal?: FreshnessSignal;
  /** 加载中时的骨架行数 */
  skeletonLines?: number;
  children: (data: T) => ReactNode;
}

export function QueryBlock<T>({ query, need, requireCluster = false, isEmpty, empty, signal, skeletonLines = 3, children }: QueryBlockProps<T>) {
  const { t } = useI18n();
  const can = useCan();
  const { hasCluster, listLoaded, clusterId } = useCurrentCluster();
  // 与顶栏同一份查询（同一个键，走缓存）；不看信号的块不取
  const fresh = useQuery({ ...signalFreshnessQuery(clusterId), enabled: signal !== undefined && clusterId !== "" });
  const sig = signal ? fresh.data?.signals.find((x) => x.signal === signal) : undefined;
  if (need && !can(need)) return <div className="card-bd"><Locked need={need} /></div>;

  const data = query.data;
  const hasData = data !== undefined;
  const state = resolveViewState({
    requireCluster,
    clusterListLoaded: listLoaded,
    hasCluster,
    hasData,
    isEmpty: hasData && isEmpty !== undefined && isEmpty(data),
    isPending: query.isPending,
    isError: query.isError,
    isRefetchError: query.isRefetchError,
  });
  const s = t.ui.states;
  // 观测查询的失败码优先（更细），否则按新接口的原因代码
  const viewCode = viewErrorCode(query.error);
  const reason = query.error ? (observeFailureReason(query.error, t.observeFailure) ?? (viewCode ? s.viewErrors[viewCode] : null)) : null;

  if (state === "no-cluster") {
    return (
      <div className="card-bd">
        <div className="lock">
          <Icon name="server" />
          <b>{s.noClusterTitle}</b>
          <span>{s.noClusterDesc}</span>
          <Btn small variant="primary" href={paths.settings("clusters")}>{s.goRegister}</Btn>
        </div>
      </div>
    );
  }
  // 集群还没上报快照：不是「加载失败」，是还没有数据
  if (state === "error" && viewCode === "no_snapshot") return <Empty>{s.noSnapshot}</Empty>;
  if (state === "error") {
    return (
      <div className="card-bd">
        <div className="lock">
          <Icon name="alert" />
          <b>{s.loadFailed}</b>
          {reason && <span>{reason}</span>}
          <Btn small onClick={() => void query.refetch()}>{t.ui.common.retry}</Btn>
        </div>
      </div>
    );
  }
  if (state === "loading" || data === undefined) {
    return (
      <div className="card-bd" aria-busy="true" aria-label={s.loading}>
        {Array.from({ length: skeletonLines }, (_, i) => <Skeleton key={i} width={i === 0 ? "40%" : i % 2 ? "100%" : "80%"} />)}
      </div>
    );
  }
  if (state === "empty") return <Empty>{empty}</Empty>;
  return (
    <>
      {state === "stale" && (
        <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
          <Icon name="alert" />
          <span>{s.refreshFailed}{reason ? `：${reason}` : ""}</span>
        </p>
      )}
      {sig?.status === "stale" ? (
        <div className="is-stale">
          <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
            <Icon name="alert" />
            <span>{sig.lastDataAt ? fill(s.stale, { time: shortDateTime(sig.lastDataAt, new Date()) }) : s.staleNever}</span>
          </p>
          <div className="stale-body">{children(data)}</div>
        </div>
      ) : (
        children(data)
      )}
    </>
  );
}
