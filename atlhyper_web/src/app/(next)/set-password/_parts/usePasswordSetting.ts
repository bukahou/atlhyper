"use client";

/** 交新密码：设好就登录进来，以前的登录与外部程序都退干净了才走，没退干净的留在这一页说 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, type UseMutationOptions } from "@tanstack/react-query";
import { useApplyLogin } from "@/hooks/useApplyLogin";
import { accountFailure, type AccountFailureKind } from "@/lib/login/account-failure";
import type { SessionData } from "@/lib/login/session-token";

export interface PasswordSetAnswer {
  /** null = 设好了，但这台没登录上，要用新密码登录 */
  session: SessionData | null;
  sessionsKept: boolean;
  programsKept: boolean;
}

export function usePasswordSetting<Request>(mutation: UseMutationOptions<PasswordSetAnswer, Error, Request>, next: string, codeRefused: AccountFailureKind) {
  const router = useRouter();
  const applyLogin = useApplyLogin();
  const setting = useMutation(mutation);
  // 有一次交上去没收到回答：那一次可能已经设好了，之后说「码不对」多半就是这个原因
  const [unanswered, setUnanswered] = useState(false);
  const submit = (request: Request, onSet?: () => void) =>
    setting.mutate(request, {
      onSuccess: ({ session, sessionsKept, programsKept }) => {
        onSet?.();
        if (!session) return;
        applyLogin(session);
        if (!sessionsKept && !programsKept) router.replace(next);
      },
      onError: (error) => {
        if (accountFailure(error).kind === "noAnswer") setUnanswered(true);
      },
    });
  const failed = setting.isError ? accountFailure(setting.error).kind : null;
  return { setting, submit, maybeDone: failed === "noAnswer" || (unanswered && failed === codeRefused) };
}
