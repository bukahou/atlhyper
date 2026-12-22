import { create } from "zustand";
import type { UserInfo, Permission } from "@/types/auth";
import { getMe } from "@/api/auth";
import { connectSession, logoutSession, session } from "@/api/session";
import type { SessionData } from "@/lib/session-token";

/**
 * 登录态：本地只记「是谁」（显示用，可以放 localStorage）；
 * 访问令牌只在内存里（api/session），刷新令牌在 HttpOnly Cookie 里 —— ⛔ 两者都不进 localStorage。
 * 页面刚打开时本地记着用户，第一个请求会先用 Cookie 换一张访问令牌；换不到就回到访客。
 */
interface AuthStore {
  user: UserInfo | null;
  isAuthenticated: boolean;
  // 权限只来自 /api/v2/auth/me（后端唯一权限源）；取到之前一律视为无权限
  permissions: Permission[];
  /** 这个身份的权限取到过。为假时是「还不知道」，⛔ 不能说成「没有权限」 */
  meLoaded: boolean;
  /** 权限连着几次没取到；取到就归零 */
  meFailures: number;
  isLoginDialogOpen: boolean;
  pendingAction: (() => void) | null;

  // Actions
  /** 登录成功（密码登录的响应、外部登录回来后换到的令牌） */
  setSession: (data: SessionData) => void;
  setUser: (user: UserInfo) => void;
  /** 退出登录：服务端作废这次登录后才清本地；作废不了时抛错、登录态不变 */
  logout: () => Promise<void>;
  /** 登录已失效（换不到新令牌）：只清本地 */
  expire: () => void;
  /** 外部登录回来：登录已建在 Cookie 里，换一张访问令牌并取权限；换不到为 false */
  completeExternalLogin: () => Promise<boolean>;
  refreshMe: () => Promise<void>;
  openLoginDialog: (pendingAction?: () => void) => void;
  closeLoginDialog: () => void;
  executePendingAction: () => void;
}

const USER_KEY = "user";

const readStoredUser = (): UserInfo | null => {
  if (typeof window === "undefined") return null;
  try {
    const raw = localStorage.getItem(USER_KEY);
    return raw && raw !== "undefined" && raw !== "null" ? (JSON.parse(raw) as UserInfo) : null;
  } catch {
    return null;
  }
};

const storeUser = (user: UserInfo | null) => {
  try {
    if (user) localStorage.setItem(USER_KEY, JSON.stringify(user));
    else localStorage.removeItem(USER_KEY);
  } catch {
    // 存不了（隐私模式等）只影响刷新页面后要不要先去换令牌
  }
};

const initialUser = readStoredUser();

// 以前的版本把登录令牌存在 localStorage 里：现在不认了（没有会话编号），也不该留着
try {
  globalThis.localStorage?.removeItem("token");
} catch {
  // 读写不了 localStorage 时本来也没存过
}

export class LogoutFailedError extends Error {
  constructor() {
    super("logout failed");
    this.name = "LogoutFailedError";
  }
}

/** 换了身份：上一个身份的权限作废，回到「还不知道」 */
const UNKNOWN_PERMISSIONS = { permissions: [] as Permission[], meLoaded: false };

/** 取权限的序号：换身份前后各取一次时，只认最后发出的那次 */
let meRequest = 0;

export const useAuthStore = create<AuthStore>((set, get) => ({
  user: initialUser,
  isAuthenticated: initialUser !== null,
  permissions: [],
  meLoaded: false,
  meFailures: 0,
  isLoginDialogOpen: false,
  pendingAction: null,

  setSession: (data: SessionData) => {
    session.set(data.accessToken, data.expiresIn);
    storeUser(data.user);
    set({ user: data.user, isAuthenticated: true, ...UNKNOWN_PERMISSIONS });
    void get().refreshMe();
  },

  setUser: (user: UserInfo) => {
    storeUser(user);
    set({ user });
  },

  logout: async () => {
    if (!(await logoutSession())) throw new LogoutFailedError();
    get().expire();
  },

  expire: () => {
    session.clear();
    storeUser(null);
    set({ user: null, isAuthenticated: false, ...UNKNOWN_PERMISSIONS });
    void get().refreshMe(); // 回到访客权限
  },

  completeExternalLogin: async () => {
    const token = await session.renew().catch(() => null);
    if (!token) return false;
    await get().refreshMe();
    return true;
  },

  refreshMe: async () => {
    const request = ++meRequest;
    try {
      const res = await getMe();
      if (request !== meRequest) return;
      const me = res.data.data;
      if (!me.user && get().user) {
        // 本地记着登录、后端不认（如在别处被停用）→ 清掉本地登录态
        session.clear();
        storeUser(null);
        set({ user: null, isAuthenticated: false });
      } else if (me.user) {
        storeUser(me.user);
        set({ user: me.user, isAuthenticated: true });
      }
      set({ permissions: me.permissions ?? [], meLoaded: true, meFailures: 0 });
    } catch {
      if (request !== meRequest) return;
      // 没取到：同一个人取到过就沿用那一次的（要不要放行由后端每次请求再判）；没取到过就仍是「还不知道」，
      // 权限列表保持为空，写操作照样不放出来。由 useSessionBootstrap 稍后重取
      set({ meFailures: get().meFailures + 1 });
    }
  },

  openLoginDialog: (pendingAction?: () => void) => {
    set({ isLoginDialogOpen: true, pendingAction: pendingAction || null });
  },

  closeLoginDialog: () => {
    set({ isLoginDialogOpen: false, pendingAction: null });
  },

  executePendingAction: () => {
    const { pendingAction } = get();
    if (pendingAction) {
      pendingAction();
      set({ pendingAction: null });
    }
  },
}));

// 续期换到新令牌时更新显示的用户；换不到时回到访客
connectSession({
  isLoggedIn: () => useAuthStore.getState().user !== null,
  onRenewed: (data) => {
    storeUser(data.user);
    const samePerson = useAuthStore.getState().user?.id === data.user.id;
    useAuthStore.setState({ user: data.user, isAuthenticated: true, ...(samePerson ? {} : UNKNOWN_PERMISSIONS) });
  },
  onExpired: () => useAuthStore.getState().expire(),
});
