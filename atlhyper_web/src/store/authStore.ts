import { create } from "zustand";
import type { OwnAccount, Permission, UserInfo } from "@/types/auth";
import { changeOwnPassword, getMe } from "@/api/auth";
import { connectSession, logoutSession, session } from "@/api/session";
import { accountFailure } from "@/lib/login/account-failure";
import type { SessionData, SignInAgain } from "@/lib/login/session-token";

/** 改密码的结果，到登录页上交代 */
export interface PasswordChange {
  /** 登录时填的：账号名，没有就是邮箱 */
  username: string;
  /** maybe = 没收到回答，可能已经改好了 */
  outcome: "done" | "maybe";
  /** 以前的登录或外部程序没退干净，登录之后要再退一次 */
  leftovers: boolean;
}

/**
 * 登录态：本地只记「是谁」（显示用，可以放 localStorage）；
 * 访问令牌只在内存里（api/session），刷新令牌在 HttpOnly Cookie 里 —— ⛔ 两者都不进 localStorage。
 * 页面刚打开时本地记着用户，第一个请求会先用 Cookie 换一张访问令牌；换不到就回到访客。
 */
interface AuthStore {
  user: UserInfo | null;
  isAuthenticated: boolean;
  /** 本人能改自己账号上的哪几样；与权限一起取，没登录、还没取到为 null */
  account: OwnAccount | null;
  // 权限只来自 /api/v2/auth/me（后端唯一权限源）；取到之前一律视为无权限
  permissions: Permission[];
  /** 这个身份的权限取到过。为假时是「还不知道」，⛔ 不能说成「没有权限」 */
  meLoaded: boolean;
  /** 权限连着几次没取到；取到就归零 */
  meFailures: number;
  /** 刚改过密码（或可能改了）；登录上、自己退出之后就没有了 */
  passwordChange: PasswordChange | null;
  /** 用外部账号登录的，到了要回那边确认一次的时候，所以登录结束了：用哪一家重新登录；登录上、自己退出之后就没有了 */
  signInAgain: SignInAgain | null;

  // Actions
  /** 登录成功（密码登录的响应、外部登录回来后换到的令牌） */
  setSession: (data: SessionData) => void;
  setUser: (user: UserInfo) => void;
  /** 退出登录：服务端作废这次登录后才清本地；作废不了时抛错、登录态不变 */
  logout: () => Promise<void>;
  /** 登录已失效（换不到新令牌）：只清本地 */
  expire: () => void;
  /** 改自己的密码：改好了就全部退出，这台也回到访客；没成时抛错、登录态不变 */
  changePassword: (request: Parameters<typeof changeOwnPassword>[0]) => Promise<void>;
  /** 同一浏览器的别的标签页退出了登录（本地不再记着是谁）：跟着回到访客，不等下一个请求被拒 */
  followSignOut: () => void;
  /** 外部登录回来：登录已建在 Cookie 里，换一张访问令牌并取权限；换不到为 false */
  completeExternalLogin: () => Promise<boolean>;
  /** 整页从浏览器的缓存里恢复（按后退）：这一页停在没登录的样子、而本地已经记着有人登录时，换一张令牌跟上 */
  resumeRestoredPage: () => Promise<void>;
  refreshMe: () => Promise<void>;
}

/** localStorage 里「是谁」放在这个键下 */
export const USER_KEY = "user";

const readStoredUser = (): UserInfo | null => {
  if (typeof window === "undefined") return null;
  try {
    const raw = localStorage.getItem(USER_KEY);
    const stored = raw && raw !== "undefined" && raw !== "null" ? (JSON.parse(raw) as UserInfo) : null;
    // 以前的版本存的没有 name：先用它存着的显示名，取到当前主体后换成后端给的
    return stored && !stored.name ? { ...stored, name: stored.displayName || stored.username || "" } : stored;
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
const UNKNOWN_PERMISSIONS = { permissions: [] as Permission[], account: null, meLoaded: false };

/** 取权限的序号：换身份前后各取一次时，只认最后发出的那次 */
let meRequest = 0;

export const useAuthStore = create<AuthStore>((set, get) => ({
  user: initialUser,
  isAuthenticated: initialUser !== null,
  permissions: [],
  account: null,
  meLoaded: false,
  meFailures: 0,
  passwordChange: null,
  signInAgain: null,

  setSession: (data: SessionData) => {
    session.set(data.accessToken, data.expiresIn);
    storeUser(data.user);
    set({ user: data.user, isAuthenticated: true, passwordChange: null, signInAgain: null, ...UNKNOWN_PERMISSIONS });
    void get().refreshMe();
  },

  setUser: (user: UserInfo) => {
    storeUser(user);
    set({ user });
  },

  logout: async () => {
    if (!(await logoutSession())) throw new LogoutFailedError();
    set({ passwordChange: null, signInAgain: null });
    get().expire();
  },

  expire: () => {
    session.clear();
    storeUser(null);
    set({ user: null, isAuthenticated: false, ...UNKNOWN_PERMISSIONS });
    void get().refreshMe(); // 回到访客权限
  },

  changePassword: async (request) => {
    const tell = (outcome: PasswordChange["outcome"], leftovers: boolean) => set({ passwordChange: { username, outcome, leftovers } });
    const username = get().user?.username || get().user?.email || "";
    set({ passwordChange: null });
    try {
      await changeOwnPassword(request, (answer) => tell("done", answer.sessionsKept || answer.programsKept));
    } catch (error) {
      if (accountFailure(error).kind === "noAnswer") {
        tell("maybe", false);
        void session.renew().catch(() => null); // 登录还在不在，续一次就知道：不在了就是改好了，去登录页说
      }
      throw error;
    }
  },

  followSignOut: () => {
    if (get().user && !readStoredUser()) get().expire(); // 按现在记着的看：等着处理时那边可能又登录了
  },

  completeExternalLogin: async () => {
    const token = await session.renew().catch(() => null);
    if (!token) return false;
    set({ passwordChange: null, signInAgain: null });
    await get().refreshMe();
    return true;
  },

  resumeRestoredPage: async () => {
    if (!get().user && readStoredUser()) await get().completeExternalLogin();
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
      set({ permissions: me.permissions ?? [], account: me.account ?? null, meLoaded: true, meFailures: 0 });
    } catch {
      if (request !== meRequest) return;
      // 没取到：同一个人取到过就沿用那一次的（要不要放行由后端每次请求再判）；没取到过就仍是「还不知道」，
      // 权限列表保持为空，写操作照样不放出来。由 useSessionBootstrap 稍后重取
      set({ meFailures: get().meFailures + 1 });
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
  onExpired: (signInAgain) => {
    useAuthStore.getState().expire();
    useAuthStore.setState({ signInAgain: signInAgain ?? null });
  },
});
