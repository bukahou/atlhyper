/**
 * 关于页的取数：版本与各部分状态。状态会变（Agent 上下线、采集停了），按标准间隔刷新。
 */
import { queryOptions } from "@tanstack/react-query";
import { getAbout } from "@/api/about";
import { adminKeys } from "./keys";
import { REFRESH } from "./refresh";

export function aboutQuery(canReadAudit: boolean) {
  return queryOptions({
    queryKey: adminKeys.about(),
    queryFn: async ({ signal }) => (await getAbout(signal)).data,
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: canReadAudit,
  });
}
