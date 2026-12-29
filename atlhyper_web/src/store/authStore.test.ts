import { describe, it, expect, vi, beforeEach } from "vitest";

const getMe = vi.fn();
const changeOwnPassword = vi.fn();
vi.mock("@/api/auth", () => ({ getMe: () => getMe(), changeOwnPassword: (...a: unknown[]) => changeOwnPassword(...a) }));
const logoutSession = vi.fn();
const sessionClear = vi.fn();
const sessionSet = vi.fn();
const sessionRenew = vi.fn();
let hooks: { isLoggedIn: () => boolean; onRenewed: (s: unknown) => void; onExpired: (again?: { provider: string }) => void } | null = null;
vi.mock("@/api/session", () => ({
  logoutSession: () => logoutSession(),
  session: { clear: () => sessionClear(), set: (...a: unknown[]) => sessionSet(...a), renew: () => sessionRenew() },
  connectSession: (h: typeof hooks) => (hooks = h),
}));

// node 环境没有 localStorage：给一个内存实现
const mem = new Map<string, string>();
globalThis.localStorage = {
  getItem: (k: string) => mem.get(k) ?? null,
  setItem: (k: string, v: string) => void mem.set(k, v),
  removeItem: (k: string) => void mem.delete(k),
  clear: () => mem.clear(),
  key: () => null,
  length: 0,
} as Storage;

mem.set("token", "old-jwt-placeholder");
mem.set("user", JSON.stringify({ id: 7, username: "alice", displayName: "", email: "", role: 1 }));
vi.stubGlobal("window", {}); // 只有浏览器里才读存着的「是谁」
const { useAuthStore } = await import("./authStore");
vi.unstubAllGlobals();

describe("旧版本留下的令牌", () => {
  it("加载时清掉 localStorage 里的旧令牌", () => {
    // 模块加载时（上面的 import）已执行；beforeEach 会清 mem，所以这里单独看导入后的那一刻
    expect(tokenAtImport).toBe(false);
  });
});

const tokenAtImport = mem.has("token");
const userAtImport = useAuthStore.getState().user;

describe("旧版本存下的「是谁」", () => {
  it("没有现成的称呼：先用它存着的显示名或账号名，侧栏不会空着或报错", () => {
    expect(userAtImport).toMatchObject({ id: 7, name: "alice" });
  });
});

/** 权限列表里有没有这一项（组件里用 useCan 读同一份列表） */
const hasPermission = (permission: string) =>
  (useAuthStore.getState().permissions as string[]).includes(permission);

const guestMe = { user: null, level: 0, permissions: ["cluster.read", "logs.stats.read"] };
const alice = { id: 7, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1 as const, kind: "local" as const };

beforeEach(() => {
  mem.clear();
  getMe.mockReset();
  logoutSession.mockReset();
  sessionClear.mockReset();
  sessionSet.mockReset();
  useAuthStore.setState({ user: null, isAuthenticated: false, permissions: [], account: null, meLoaded: false, meFailures: 0, passwordChange: null, signInAgain: null });
});

describe("refreshMe", () => {
  it("访客拿到 0 级权限", async () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState().meLoaded).toBe(true);
    expect(hasPermission("cluster.read")).toBe(true);
    expect(hasPermission("logs.read")).toBe(false);
  });

  it("本地记着登录但后端不认（过期 / 禁用）→ 清掉本地登录态与内存里的令牌", async () => {
    mem.set("user", JSON.stringify(alice));
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    getMe.mockResolvedValue({ data: { data: guestMe } });
    await useAuthStore.getState().refreshMe();
    const st = useAuthStore.getState();
    expect(st.isAuthenticated).toBe(false);
    expect(st.user).toBeNull();
    expect(mem.has("user")).toBe(false);
    expect(sessionClear).toHaveBeenCalled();
  });

  it("已登录：用后端的当前用户与权限覆盖本地（角色调整即时反映）", async () => {
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    const user = { id: 7, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1 as const, kind: "local" as const };
    getMe.mockResolvedValue({ data: { data: { user, level: 1, permissions: ["cluster.read", "logs.read"] } } });
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState().user?.role).toBe(1);
    expect(hasPermission("logs.read")).toBe(true);
  });

  it("本人能改自己账号上的哪几样：跟着取到，换了人、退出之后不沿用", async () => {
    const account = { canRename: true, passwordBy: "code", canAddEmail: false };
    getMe.mockResolvedValue({ data: { data: { user: alice, account, level: 1, permissions: [] } } });
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState().account).toEqual(account);
    hooks?.onExpired();
    expect(useAuthStore.getState().account).toBeNull();
  });

  it("第一次就没取到：权限未知 —— 不当成有权限，也不说已确认（否则会写成「没有权限」）；取到后恢复", async () => {
    getMe.mockRejectedValueOnce(new Error("network"));
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState().meLoaded).toBe(false);
    expect(useAuthStore.getState().meFailures).toBe(1);
    expect(hasPermission("logs.read")).toBe(false);
    getMe.mockResolvedValue({ data: { data: { user: alice, level: 1, permissions: ["logs.read"] } } });
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState()).toMatchObject({ meLoaded: true, meFailures: 0 });
    expect(hasPermission("logs.read")).toBe(true);
  });

  it("取到过、这次没取到：沿用同一个人上一次的权限", async () => {
    useAuthStore.setState({ user: alice, isAuthenticated: true, permissions: ["logs.read"], meLoaded: true });
    getMe.mockRejectedValue(new Error("network"));
    await useAuthStore.getState().refreshMe();
    expect(useAuthStore.getState().meLoaded).toBe(true);
    expect(hasPermission("logs.read")).toBe(true);
  });

  it("换了人之后没取到：不沿用上一个人的权限", async () => {
    useAuthStore.setState({ user: alice, isAuthenticated: true, permissions: ["logs.read"], meLoaded: true });
    getMe.mockRejectedValue(new Error("network"));
    useAuthStore.getState().expire();
    expect(hasPermission("logs.read")).toBe(false);
    await vi.waitFor(() => expect(useAuthStore.getState().meFailures).toBe(1));
    expect(useAuthStore.getState().meLoaded).toBe(false);
    expect(hasPermission("logs.read")).toBe(false);
  });

  it("上一个身份的回应晚到：不覆盖新身份的权限", async () => {
    let late: (v: unknown) => void = () => {};
    getMe.mockReturnValueOnce(new Promise((resolve) => (late = resolve)));
    const first = useAuthStore.getState().refreshMe();
    getMe.mockResolvedValue({ data: { data: { user: alice, level: 1, permissions: ["logs.read"] } } });
    await useAuthStore.getState().refreshMe();
    late({ data: { data: guestMe } });
    await first;
    expect(hasPermission("logs.read")).toBe(true);
    expect(useAuthStore.getState().user).not.toBeNull();
  });
});

describe("登录态：令牌不进 localStorage", () => {
  it("登录成功：访问令牌交给内存保管，本地只记用户", () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    useAuthStore.getState().setSession({ accessToken: "access-placeholder", expiresIn: 900, user: alice as never });
    expect(sessionSet).toHaveBeenCalledWith("access-placeholder", 900);
    expect([...mem.keys()]).toEqual(["user"]);
    expect([...mem.values()].join()).not.toContain("access-placeholder");
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it("退出：服务端作废成功才清本地；作废不了时报错、登录态不变", async () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    logoutSession.mockResolvedValue(false);
    await expect(useAuthStore.getState().logout()).rejects.toThrow();
    expect(useAuthStore.getState().user).not.toBeNull();
    logoutSession.mockResolvedValue(true);
    await useAuthStore.getState().logout();
    expect(useAuthStore.getState().user).toBeNull();
    expect(sessionClear).toHaveBeenCalled();
  });

  it("续期换不到（会话模块报过期）：回到访客；换到了更新显示的用户", () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    expect(hooks?.isLoggedIn()).toBe(true);
    hooks?.onRenewed({ accessToken: "a", expiresIn: 900, user: { ...alice, displayName: "Alice2" } });
    expect(useAuthStore.getState().user?.displayName).toBe("Alice2");
    hooks?.onExpired();
    expect(useAuthStore.getState().user).toBeNull();
    expect(hooks?.isLoggedIn()).toBe(false);
  });
});

describe("改自己的密码", () => {
  const request = { currentPassword: "x", newPassword: "y" };
  const change = () => useAuthStore.getState().changePassword(request);
  const told = () => useAuthStore.getState().passwordChange;
  const noAnswer = () => Object.assign(new Error("network"), { isAxiosError: true });
  /** 改好了：交代完，这台回到访客 */
  const changes = (sessionsKept: boolean, programsKept: boolean) =>
    changeOwnPassword.mockImplementation(async (_: unknown, onChanged: (a: unknown) => void) => {
      onChanged({ sessionsKept, programsKept });
      hooks?.onExpired();
    });

  beforeEach(() => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    sessionRenew.mockReset().mockResolvedValue(null);
    changeOwnPassword.mockReset();
    useAuthStore.setState({ user: alice, isAuthenticated: true });
  });

  it("改好了：回到访客，登录名与退没退干净留给登录页说；登录上就没有了", async () => {
    for (const [sessionsKept, programsKept] of [[false, false], [true, false], [false, true]]) {
      useAuthStore.setState({ user: alice, isAuthenticated: true });
      changes(sessionsKept, programsKept);
      await change();
      expect(useAuthStore.getState().user).toBeNull();
      expect(told()).toEqual({ username: "alice", outcome: "done", leftovers: sessionsKept || programsKept });
    }
    expect(changeOwnPassword.mock.calls[0][0]).toEqual(request);
    useAuthStore.getState().setSession({ accessToken: "a", expiresIn: 900, user: alice });
    expect(told()).toBeNull();
  });

  it("没有账号名的：登录页上填好的是邮箱", async () => {
    useAuthStore.setState({ user: { ...alice, username: "", email: "alice@example.com" }, isAuthenticated: true });
    changes(false, false);
    await change();
    expect(told()?.username).toBe("alice@example.com");
  });

  it("没改成（有回答）：抛错、登录态不变，没有要交代的，也不去续期", async () => {
    useAuthStore.setState({ passwordChange: { username: "alice", outcome: "maybe", leftovers: false } }); // 上一次没收到回答
    changeOwnPassword.mockRejectedValue(Object.assign(noAnswer(), { response: { status: 403, data: { code: "bad_credentials" } } }));
    await expect(change()).rejects.toThrow();
    expect(useAuthStore.getState().user).not.toBeNull();
    expect(told()).toBeNull();
    expect(sessionRenew).not.toHaveBeenCalled();
  });

  it("没收到回答：可能改好了，续一次期看登录还在不在", async () => {
    changeOwnPassword.mockRejectedValue(noAnswer());
    await expect(change()).rejects.toThrow("network");
    expect(told()).toEqual({ username: "alice", outcome: "maybe", leftovers: false });
    expect(sessionRenew).toHaveBeenCalledTimes(1);
  });

  it("之后自己退出、换外部账号登录：不再提改密码的事", async () => {
    const maybe = { username: "alice", outcome: "maybe" as const, leftovers: false };
    useAuthStore.setState({ passwordChange: maybe });
    logoutSession.mockResolvedValue(true);
    await useAuthStore.getState().logout();
    expect(told()).toBeNull();
    useAuthStore.setState({ passwordChange: maybe });
    sessionRenew.mockResolvedValue("access-placeholder");
    await useAuthStore.getState().completeExternalLogin();
    expect(told()).toBeNull();
  });
});

describe("别的标签页退出了", () => {
  const follow = () => {
    vi.stubGlobal("window", {});
    useAuthStore.getState().followSignOut();
    vi.unstubAllGlobals();
  };

  it("本地不再记着是谁：跟着回到访客", () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    follow();
    expect(useAuthStore.getState().user).toBeNull();
    expect(sessionClear).toHaveBeenCalled();
  });

  it("轮到处理时那边已经又登录了：不动，⛔ 不把那边刚记下的删掉", () => {
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    mem.set("user", JSON.stringify(alice));
    follow();
    expect(useAuthStore.getState().user).not.toBeNull();
    expect(mem.has("user")).toBe(true);
  });
});

describe("外部登录回来", () => {
  it("用 Cookie 换到访问令牌才算登录完成；换不到为 false", async () => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    sessionRenew.mockResolvedValueOnce("access-placeholder");
    expect(await useAuthStore.getState().completeExternalLogin()).toBe(true);
    expect(getMe).toHaveBeenCalled();
    sessionRenew.mockResolvedValueOnce(null);
    expect(await useAuthStore.getState().completeExternalLogin()).toBe(false);
    sessionRenew.mockRejectedValueOnce(new Error("unavailable"));
    expect(await useAuthStore.getState().completeExternalLogin()).toBe(false);
  });
});

describe("按后退回来的页面（浏览器整页缓存着、脚本停在离开时的样子）", () => {
  const restore = () => {
    vi.stubGlobal("window", {});
    return useAuthStore.getState().resumeRestoredPage().finally(() => vi.unstubAllGlobals());
  };

  it("离开之后登录过：换一张令牌跟上", async () => {
    useAuthStore.setState({ user: null, isAuthenticated: false });
    mem.set("user", JSON.stringify(alice));
    sessionRenew.mockReset().mockResolvedValueOnce("access-placeholder");
    getMe.mockResolvedValue({ data: { data: { user: alice, level: 1, permissions: [] } } });
    await restore();
    expect(sessionRenew).toHaveBeenCalledTimes(1);
    expect(useAuthStore.getState().user).toMatchObject({ id: 7 });
  });

  it("本来就登录着、或一直没人登录：什么都不做（没登录的人去换令牌会被当成登录过期）", async () => {
    sessionRenew.mockReset();
    useAuthStore.setState({ user: alice, isAuthenticated: true });
    mem.set("user", JSON.stringify(alice));
    await restore();
    useAuthStore.setState({ user: null, isAuthenticated: false });
    mem.delete("user");
    await restore();
    expect(sessionRenew).not.toHaveBeenCalled();
  });
});

describe("该回那边确认一次了", () => {
  beforeEach(() => {
    getMe.mockResolvedValue({ data: { data: guestMe } });
    useAuthStore.setState({ user: alice, isAuthenticated: true });
  });
  const again = () => useAuthStore.getState().signInAgain;

  it("回到访客，记着要用哪一家重新登录；登录上之后就没有了", () => {
    hooks!.onExpired({ provider: "corp" });
    expect(useAuthStore.getState().user).toBeNull();
    expect(again()).toEqual({ provider: "corp" });
    useAuthStore.getState().setSession({ accessToken: "a", expiresIn: 900, user: alice });
    expect(again()).toBeNull();
  });

  it("用外部账号登录回来也一样；之后别的原因结束的不再提", async () => {
    hooks!.onExpired({ provider: "corp" });
    sessionRenew.mockResolvedValue("a2");
    await useAuthStore.getState().completeExternalLogin();
    expect(again()).toBeNull();
    hooks!.onExpired({ provider: "corp" });
    hooks!.onExpired();
    expect(again()).toBeNull();
  });

  it("自己退出之后不提", async () => {
    useAuthStore.setState({ signInAgain: { provider: "corp" } });
    logoutSession.mockResolvedValue(true);
    await useAuthStore.getState().logout();
    expect(again()).toBeNull();
  });
});
