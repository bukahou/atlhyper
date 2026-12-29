import { beforeEach, describe, expect, it, vi } from "vitest";
import { resumeStore } from "./reauth-resume";

const memory = new Map<string, string>();
vi.stubGlobal("sessionStorage", { getItem: (k: string) => memory.get(k) ?? null, setItem: (k: string, v: string) => void memory.set(k, v), removeItem: (k: string) => void memory.delete(k) });

describe("离开去确认身份之前留下正在做的事", () => {
  const doing = { kind: "addMembers", draft: { text: "alice@example.com", role: 3 } };
  beforeEach(() => memory.clear());

  it("同一个人回到同一页：取得到，只取得到一次", () => {
    resumeStore.keep({ userId: 1, page: "/settings/members", doing }, 0);
    expect(resumeStore.take(1, "/settings/members", 60_000)).toEqual(doing);
    expect(resumeStore.take(1, "/settings/members", 60_000)).toBeNull();
  });
  it("回来的是另一个人、别的页面、隔得太久：不接着做，也不留着", () => {
    for (const [userId, page, now] of [[2, "/settings/members", 0], [1, "/account", 0], [1, "/settings/members", 11 * 60_000]] as const) {
      resumeStore.keep({ userId: 1, page: "/settings/members", doing }, 0);
      expect(resumeStore.take(userId, page, now)).toBeNull();
      expect(memory.size).toBe(0);
    }
  });
  it("存着的不是我们写的样子：当没有", () => {
    memory.set("atlhyper-reauth-resume", "{oops");
    expect(resumeStore.take(1, "/settings/members")).toBeNull();
  });
});
