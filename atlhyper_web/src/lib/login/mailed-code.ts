/**
 * 验证码寄出之后的事（纯函数与这个标签页里的记录）：寄到哪、什么时候寄的、隔几秒才能再寄。
 *
 * 记在 sessionStorage 里，刷新页面还在第二步；码过期了就回到第一步。⛔ 不放验证码与密码：放进来的只有邮箱与几个时间。
 */
export interface MailedCode {
  email: string;
  /** 毫秒 */
  sentAt: number;
  resendAfterSeconds: number;
  codeMinutes: number;
}

const KEY = "atlhyper-mailed-code:";

const storage = (): Storage | null => {
  try {
    return globalThis.sessionStorage ?? null;
  } catch {
    return null;
  }
};

const readable = (m: MailedCode | null): m is MailedCode =>
  typeof m?.email === "string" && [m.sentAt, m.resendAfterSeconds, m.codeMinutes].every((n) => typeof n === "number");

/** what = 哪一件事（设密码、改密码、补邮箱；后两件带上是谁） */
export const mailedCodeStore = {
  keep(what: string, mailed: MailedCode): void {
    try {
      storage()?.setItem(KEY + what, JSON.stringify(mailed));
    } catch {
      // 存不了：刷新之后要从第一步来，别的不受影响
    }
  },
  /** 没有、码已经过期：null */
  read(what: string, now = Date.now()): MailedCode | null {
    try {
      const raw = storage()?.getItem(KEY + what);
      if (!raw) return null;
      const mailed = JSON.parse(raw) as MailedCode | null;
      if (readable(mailed) && now < mailed.sentAt + mailed.codeMinutes * 60_000) return mailed;
    } catch {
      // 读不出来：当没有
    }
    mailedCodeStore.drop(what);
    return null;
  },
  drop(what: string): void {
    try {
      storage()?.removeItem(KEY + what);
    } catch {
      // 同上
    }
  },
};

/** 还要等几秒才能再寄 */
export function secondsUntilResend(mailed: MailedCode, now: number): number {
  const left = Math.ceil((mailed.sentAt + mailed.resendAfterSeconds * 1000 - now) / 1000);
  return Math.max(0, Math.min(mailed.resendAfterSeconds, left));
}

/** 填的验证码只留数字（全角的换成半角） */
export const enteredCode = (raw: string): string => raw.normalize("NFKC").replace(/\D/g, "");
