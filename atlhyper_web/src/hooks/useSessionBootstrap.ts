"use client";

import { useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@/store/authStore";
import { useConnectionStore } from "@/store/connectionStore";
import { useClusterStore } from "@/store/clusterStore";
import { clusterListQuery } from "@/queries/session";
import { resetQueriesWhenIdentityChanges } from "@/queries/session-reset";

/** 后端在、但权限没取到时，隔这么久再取一次 */
const ME_RETRY_MS = 5_000;

/**
 * 加载会话级数据：当前主体的权限、已接入的集群。
 *
 * 只在根部的 Provider 里调用一次，全站只有一份 —— 页面切换不会重新请求。
 * 必须在 QueryClientProvider 之内调用。
 * 权限是前端唯一的权限来源；访客同样会拿到 0 级权限。
 */
export function useSessionBootstrap() {
  const refreshMe = useAuthStore((state) => state.refreshMe);
  useEffect(() => {
    void refreshMe();
  }, [refreshMe]);

  // 权限没取到：断线时等连上再取（见下），后端在就隔一会儿重取
  const meFailures = useAuthStore((state) => state.meFailures);
  const down = useConnectionStore((state) => state.down);
  useEffect(() => {
    if (meFailures === 0 || down) return;
    const timer = setTimeout(() => void refreshMe(), ME_RETRY_MS);
    return () => clearTimeout(timer);
  }, [meFailures, down, refreshMe]);

  // 换了登录身份，按旧身份取回来的缓存一律作废
  const queryClient = useQueryClient();
  useEffect(() => resetQueriesWhenIdentityChanges(queryClient), [queryClient]);

  const setClusterIds = useClusterStore((state) => state.setClusterIds);
  const setOTelAvailableMap = useClusterStore((state) => state.setOTelAvailableMap);
  const setListState = useClusterStore((state) => state.setListState);
  const { data: clusters, isError } = useQuery(clusterListQuery());

  // 连上了：权限与正在显示的数据都重取一遍
  useEffect(
    () =>
      useConnectionStore.subscribe((state, previous) => {
        if (!previous.down || state.down) return;
        void refreshMe();
        void queryClient.invalidateQueries();
      }),
    [queryClient, refreshMe],
  );

  // 后端重启后，集群要过一会儿才重新报上来：报上来时把正在显示的数据再取一遍
  const reporting = clusters === undefined ? null : clusters.length > 0;
  const wasEmpty = useRef(false);
  useEffect(() => {
    if (reporting && wasEmpty.current) void queryClient.invalidateQueries();
    if (reporting !== null) wasEmpty.current = !reporting;
  }, [reporting, queryClient]);

  useEffect(() => {
    if (!clusters) return;
    setClusterIds(clusters.map((cluster) => cluster.clusterId));
    setOTelAvailableMap(
      Object.fromEntries(clusters.map((cluster) => [cluster.clusterId, cluster.otelAvailable ?? false])),
    );
  }, [clusters, setClusterIds, setOTelAvailableMap]);

  useEffect(() => {
    setListState({ loaded: clusters !== undefined, failed: clusters === undefined && isError });
  }, [clusters, isError, setListState]);
}
