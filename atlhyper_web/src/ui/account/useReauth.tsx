"use client";

/**
 * 做一件可能要「先确认是本人」的事。
 *
 * 要不要确认由接口说了算（403 reauth_required），⛔ 不靠前端计时：先照常做，接口说要确认才弹小窗，通过之后把原来那件事再做一次，
 * 页面上填过的不动。用外部账号登录的要离开这一页：离开前把正在做的事（resume）存在这个标签页里，回来由 takeResume 取出、接着做。
 */
import { useCallback, useState, type ReactNode } from "react";
import type { components } from "@/types/api.gen";
import { reauthNeeded } from "@/lib/login/account-failure";
import { resumeStore } from "@/lib/login/reauth-resume";
import { useAuthStore } from "@/store/authStore";
import { ReauthModal } from "./ReauthModal";

interface Asking {
  need: components["schemas"]["ReauthFailure"];
  resume: unknown;
  answer: (confirmed: boolean) => void;
}

export interface Reauth {
  /** 做 action；返回 false = 取消了确认，没有做。别的错误原样抛出 */
  guard: (action: () => Promise<unknown>, resume: unknown) => Promise<boolean>;
  /** 小窗，放在页面里（要在别的弹窗后面，才盖得住它们） */
  dialog: ReactNode;
}

export function useReauth(returnTo: string): Reauth {
  const [asking, setAsking] = useState<Asking | null>(null);
  const userId = useAuthStore((s) => s.user?.id);
  const guard = useCallback<Reauth["guard"]>(async (action, resume) => {
    for (;;) {
      try {
        await action();
        return true;
      } catch (error) {
        const need = reauthNeeded(error);
        if (!need) throw error;
        const confirmed = await new Promise<boolean>((resolve) =>
          setAsking({
            need,
            resume,
            answer: (yes) => {
              setAsking(null);
              resolve(yes);
            },
          }),
        );
        if (!confirmed) return false;
      }
    }
  }, []);
  return {
    guard,
    dialog: asking && (
      <ReauthModal need={asking.need} returnTo={returnTo} onLeave={() => userId !== undefined && resumeStore.keep({ userId, page: returnTo, doing: asking.resume })} onAnswer={asking.answer} />
    ),
  };
}
