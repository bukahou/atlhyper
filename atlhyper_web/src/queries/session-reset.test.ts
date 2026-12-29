import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAuthStore } from "@/store/authStore";
import { resetQueriesWhenIdentityChanges } from "./session-reset";

const alice = { id: 7, name: "alice", username: "alice", displayName: "", email: "", role: 1 as const, kind: "local" as const };

/** 页面上正在显示的一个查询，取过一次了 */
async function shown(queryClient: QueryClient, key: string) {
  const fetched = vi.fn(async () => `${key} as ${useAuthStore.getState().user?.name ?? "guest"}`);
  const options = { queryKey: [key], queryFn: fetched, staleTime: Infinity };
  const observer = new QueryObserver(queryClient, options);
  const unsubscribe = observer.subscribe(() => {});
  await vi.waitFor(() => expect(observer.getCurrentResult().data).toBeDefined());
  fetched.mockClear();
  return { fetched, unsubscribe, data: () => observer.getCurrentResult().data, disable: () => observer.setOptions({ ...options, enabled: false }) };
}

describe("resetQueriesWhenIdentityChanges", () => {
  let queryClient: QueryClient;
  beforeEach(() => {
    queryClient = new QueryClient();
    useAuthStore.setState({ user: alice });
  });
  afterEach(() => {
    queryClient.clear();
    useAuthStore.setState({ user: null });
  });

  it("身份变化（登录 / 登出 / 换人）：旧身份取回来的当场丢掉，正在显示的按新身份重取一次", async () => {
    const services = await shown(queryClient, "services");
    const stop = resetQueriesWhenIdentityChanges(queryClient);
    for (const [user, name] of [[null, "guest"], [alice, "alice"], [{ ...alice, id: 8, name: "bob" }, "bob"]] as const) {
      useAuthStore.setState({ user });
      expect(services.data()).toBeUndefined();
      await vi.waitFor(() => expect(services.data()).toBe(`services as ${name}`));
      expect(services.fetched).toHaveBeenCalledTimes(1);
      services.fetched.mockClear();
    }
    stop();
    services.unsubscribe();
  });

  it("新身份看不了、界面跟着停用了的：不再去取", async () => {
    const [services, applicants] = [await shown(queryClient, "services"), await shown(queryClient, "applicants")];
    const stop = resetQueriesWhenIdentityChanges(queryClient);
    const stopView = useAuthStore.subscribe(({ user }) => user === null && queueMicrotask(applicants.disable)); // 界面随后按新身份重画
    useAuthStore.setState({ user: null });
    await vi.waitFor(() => expect(services.fetched).toHaveBeenCalledTimes(1));
    expect(applicants.fetched).not.toHaveBeenCalled();
    expect(applicants.data()).toBeUndefined();
    [stop, stopView, services.unsubscribe, applicants.unsubscribe].forEach((f) => f());
  });

  it("同一个人续期、改显示名、权限刷新都不重置；取消订阅后不再响应", async () => {
    const services = await shown(queryClient, "services");
    const stop = resetQueriesWhenIdentityChanges(queryClient);
    useAuthStore.setState({ user: { ...alice, displayName: "Alice" } });
    useAuthStore.setState({ meLoaded: true });
    stop();
    useAuthStore.setState({ user: null });
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(services.data()).toBe("services as alice");
    expect(services.fetched).not.toHaveBeenCalled();
    services.unsubscribe();
  });
});
