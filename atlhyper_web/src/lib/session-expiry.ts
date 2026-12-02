/**
 * 登录过期的提示：后端对身份无效的请求按访客处理，只有要权限的接口回 401。
 * 收到 401 且本地还算登录着时重取一次身份；后端不认了（本地登录态被清掉）才提示一次，
 * 同时几个请求一起 401 只重取一次。只认事件类型，不看报错文字。
 */
export interface SessionExpiryDeps {
  subscribe: (listener: (e: { type: string }) => void) => () => void;
  isLoggedIn: () => boolean;
  refresh: () => Promise<void>;
  onExpired: () => void;
}

export function watchSessionExpiry({ subscribe, isLoggedIn, refresh, onExpired }: SessionExpiryDeps): () => void {
  let checking = false;
  return subscribe((e) => {
    if (e.type !== "unauthorized" || checking || !isLoggedIn()) return;
    checking = true;
    void refresh().finally(() => {
      checking = false;
      if (!isLoggedIn()) onExpired();
    });
  });
}
