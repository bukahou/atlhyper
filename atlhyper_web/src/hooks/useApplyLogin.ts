"use client";

/**
 * 把登录结果写进会话：令牌与用户进 authStore，可见集群进 clusterStore。
 * 账号密码登录（新旧界面）都走这里，写法只有一份。
 */
import { useAuthStore } from "@/store/authStore";
import { useClusterStore } from "@/store/clusterStore";
import type { LoginResponse } from "@/types/auth";

export function useApplyLogin(): (data: LoginResponse) => void {
  const setLoginData = useAuthStore((s) => s.setLoginData);
  const setClusterIds = useClusterStore((s) => s.setClusterIds);
  return (data) => {
    setLoginData(data);
    if (data.cluster_ids?.length > 0) setClusterIds(data.cluster_ids);
  };
}
