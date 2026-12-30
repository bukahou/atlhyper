/**
 * 见过的服务的身份与环境：外壳取一次，每一页写服务名、选环境都用这一份。新服务、没好的事件数一分钟内跟上。
 */
import { queryOptions } from "@tanstack/react-query";
import { getServiceDirectory } from "@/api/service-directory";
import { withFields } from "@/lib/unreadable";
import { serviceKeys } from "./keys-ui";
import { REFRESH } from "./refresh";

export function serviceDirectoryQuery(clusterId: string) {
  return queryOptions({
    queryKey: serviceKeys.directory(clusterId),
    queryFn: async ({ signal }) => withFields((await getServiceDirectory(clusterId, signal)).data, "services", "environments"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    // 每个写服务名的地方都读它：失败之后不因为又画出一个名字就再取一遍，等下一分钟或点重试
    retryOnMount: false,
    enabled: clusterId !== "",
  });
}
