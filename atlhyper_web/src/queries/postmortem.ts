/**
 * 复盘的查询与写操作。正在起草时 10 秒一刷（起草在后台进行），否则慢档。
 * 写操作成功后直接放进缓存，并让事件列表与详情重取（列表有「复盘」一列）。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { getPostmortem, postmortemAction, updatePostmortem, type Postmortem, type PostmortemAction, type PostmortemUpdate } from "@/api/postmortem";
import { aiopsKeys } from "./keys";
import { REFRESH } from "./refresh";

export function postmortemQuery(incidentId: string, canManage: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.postmortem(incidentId),
    queryFn: ({ signal }) => getPostmortem(incidentId, signal),
    refetchInterval: (q) => (q.state.data?.drafting ? REFRESH.fast : REFRESH.slow),
    enabled: canManage && incidentId !== "",
  });
}

function settle(client: QueryClient, saved: Postmortem) {
  client.setQueryData(aiopsKeys.postmortem(saved.incidentId), saved);
  return Promise.all([
    client.invalidateQueries({ queryKey: aiopsKeys.incidentDetail(saved.incidentId) }),
    client.invalidateQueries({ queryKey: ["aiops", "incident-page"] }),
  ]);
}

export function updatePostmortemMutation() {
  return mutationOptions({
    mutationFn: ({ id, update }: { id: string; update: PostmortemUpdate }) => updatePostmortem(id, update),
    onSuccess: (saved, _v, _r, context) => settle(context.client, saved),
  });
}

export function postmortemActionMutation() {
  return mutationOptions({
    mutationFn: ({ id, action, replaceEdited }: { id: string; action: PostmortemAction; replaceEdited?: boolean }) => postmortemAction(id, action, replaceEdited),
    onSuccess: (saved, _v, _r, context) => settle(context.client, saved),
  });
}
