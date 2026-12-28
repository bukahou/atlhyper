/**
 * 去外部登录确认是本人之前，把正在做的事留在这个标签页里（sessionStorage），回来接着做。
 *
 * 只认同一个人、同一个页面、十分钟以内的；取出来就删。⛔ 不放密码与设定码：放进来的只有填过的表单（账号名、等级……）与要做哪件事。
 */
const KEY = "atlhyper-reauth-resume";
const KEEP_MS = 10 * 60_000;

export interface Resume {
  userId: number;
  page: string;
  doing: unknown;
}

const storage = (): Storage | null => {
  try {
    return globalThis.sessionStorage ?? null;
  } catch {
    return null;
  }
};

export const resumeStore = {
  keep(r: Resume, now = Date.now()): void {
    try {
      storage()?.setItem(KEY, JSON.stringify({ ...r, at: now }));
    } catch {
      // 存不了：回来之后要重填，别的不受影响
    }
  },
  /** 没有、不是这个人的、不是这一页的、太久了：null */
  take(userId: number, page: string, now = Date.now()): unknown {
    try {
      const raw = storage()?.getItem(KEY);
      if (!raw) return null;
      storage()?.removeItem(KEY);
      const r = JSON.parse(raw) as Resume & { at: number };
      return r.userId === userId && r.page === page && now - r.at < KEEP_MS ? r.doing : null;
    } catch {
      return null;
    }
  },
};
