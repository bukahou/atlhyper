/**
 * 登录身份变化时丢弃已缓存的数据
 */
import { notifyManager, type QueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@/store/authStore";

/**
 * 登录、登出、登录失效或换了一个人（用户变化）时，把所有查询重置：
 * 缓存里的数据是按上一个身份的权限取回来的，换了身份就不能再显示；
 * 正在显示的查询会按新身份重新取数。访问令牌按时续期不算换身份（同一个人）。
 * 重取排在界面按新身份重画之后（不用 resetQueries：它当场就取）：新身份看不了的那几个这时已经停用，不会再去取一次、被拒绝。
 *
 * 返回取消订阅的函数。
 */
export function resetQueriesWhenIdentityChanges(queryClient: QueryClient): () => void {
  return useAuthStore.subscribe((state, previous) => {
    if ((state.user?.id ?? null) !== (previous.user?.id ?? null)) {
      notifyManager.batch(() => queryClient.getQueryCache().getAll().forEach((query) => query.reset()));
      setTimeout(() => void queryClient.refetchQueries({ type: "active" }, { cancelRefetch: false }));
    }
  });
}
