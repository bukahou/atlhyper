import { beforeEach, describe, expect, it, vi } from "vitest";
import { enteredCode, mailedCodeStore, secondsUntilResend } from "./mailed-code";

const memory = new Map<string, string>();
vi.stubGlobal("sessionStorage", { getItem: (k: string) => memory.get(k) ?? null, setItem: (k: string, v: string) => void memory.set(k, v), removeItem: (k: string) => void memory.delete(k) });

const T0 = 1_800_000_000_000;
const sent = { email: "chen@example.com", sentAt: T0, resendAfterSeconds: 60, codeMinutes: 10 };

describe("验证码寄出之后记在这个标签页里：刷新了还在第二步", () => {
  beforeEach(() => memory.clear());

  it("同一件事取得到，取了不删；换一件事、不要了就没有", () => {
    mailedCodeStore.keep("set-password", sent);
    expect(mailedCodeStore.read("set-password", T0 + 60_000)).toEqual(sent);
    expect(mailedCodeStore.read("set-password", T0 + 60_000)).toEqual(sent);
    expect(mailedCodeStore.read("change-password:1", T0 + 60_000)).toBeNull();
    mailedCodeStore.drop("set-password");
    expect(mailedCodeStore.read("set-password", T0)).toBeNull();
  });

  it("码已经过期的不接着：回到第一步重新寄；也不留着", () => {
    mailedCodeStore.keep("set-password", sent);
    expect(mailedCodeStore.read("set-password", T0 + 10 * 60_000)).toBeNull();
    expect(memory.size).toBe(0);
  });

  it("存着的不是我们写的样子：当没有", () => {
    for (const raw of ["{oops", "null", '{"email":1}']) {
      memory.set("atlhyper-mailed-code:set-password", raw);
      expect(mailedCodeStore.read("set-password", T0)).toBeNull();
    }
  });
});

it("还要等几秒才能再寄：向上取整，到了就是 0；钟往回拨了也不会比后端给的更久", () => {
  expect(secondsUntilResend(sent, T0)).toBe(60);
  expect(secondsUntilResend(sent, T0 + 12_300)).toBe(48);
  expect(secondsUntilResend(sent, T0 + 60_000)).toBe(0);
  expect(secondsUntilResend(sent, T0 - 5_000)).toBe(60);
});

it("填的验证码只留数字：从信里复制来的可能带空格", () => {
  expect(enteredCode(" 482 913\n")).toBe("482913");
  expect(enteredCode("４８２９１３"), "全角的也认").toBe("482913");
});
