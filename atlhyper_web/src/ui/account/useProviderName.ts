"use client";

/** 外部登录的一家怎么称呼：按钮上的名字；现在没开着的写它的代号 */
import { useQuery } from "@tanstack/react-query";
import { authProvidersQuery } from "@/queries/session";

export function useProviderName(enabled = true): (id: string | undefined) => string {
  const { data } = useQuery({ ...authProvidersQuery(), enabled });
  return (id) => data?.find((p) => p.id === id)?.displayName ?? id ?? "";
}
