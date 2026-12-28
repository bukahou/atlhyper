import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useAuthStore } from "@/store/authStore";
import { resetQueriesWhenIdentityChanges } from "./session-reset";

describe("resetQueriesWhenIdentityChanges", () => {
  afterEach(() => useAuthStore.setState({ user: null }));
  const alice = { id: 7, name: "alice", username: "alice", displayName: "", email: "", role: 1 as const, kind: "local" as const };

  it("身份变化（登录 / 登出 / 换人）时重置全部查询", () => {
    const queryClient = new QueryClient();
    const reset = vi.spyOn(queryClient, "resetQueries").mockResolvedValue();
    const unsubscribe = resetQueriesWhenIdentityChanges(queryClient);

    useAuthStore.setState({ user: alice });
    expect(reset).toHaveBeenCalledTimes(1);

    useAuthStore.setState({ user: null });
    expect(reset).toHaveBeenCalledTimes(2);
    unsubscribe();
  });

  it("同一个人续期、改显示名、权限刷新都不重置", () => {
    const queryClient = new QueryClient();
    const reset = vi.spyOn(queryClient, "resetQueries").mockResolvedValue();
    const unsubscribe = resetQueriesWhenIdentityChanges(queryClient);

    useAuthStore.setState({ user: alice });
    reset.mockClear();
    useAuthStore.setState({ user: { ...alice, displayName: "Alice" } });
    useAuthStore.setState({ meLoaded: true });
    expect(reset).not.toHaveBeenCalled();
    unsubscribe();
  });

  it("取消订阅后不再响应", () => {
    const queryClient = new QueryClient();
    const reset = vi.spyOn(queryClient, "resetQueries").mockResolvedValue();
    resetQueriesWhenIdentityChanges(queryClient)();

    useAuthStore.setState({ user: alice });
    expect(reset).not.toHaveBeenCalled();
  });
});
