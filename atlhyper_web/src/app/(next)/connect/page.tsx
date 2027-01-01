"use client";

/**
 * 允许页（不在外壳里）：外部程序（Claude 这类）来连接时，授权端点把浏览器送到这里，地址里带着 request=（这次连接）；
 * 请求走不下去、又不能送回给程序的带着 failed=。没登录先去登录，登录完回到这个地址接着走。
 *
 * ⚠️ 问什么、能不能允许都由后端定；这一页不许被嵌进别的网站（主控给每个响应都带着 frame-ancestors 'none'，也没有 form-action）
 */
import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { connectFailure, failedParam, type ConnectFailure } from "@/lib/login/connect-failure";
import { leaveTo } from "@/lib/login/leave-page";
import { connectStepQuery } from "@/queries/programs";
import { useAuthStore } from "@/store/authStore";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths } from "@/lib/paths";
import { ConnectPromptCard } from "./_parts/ConnectPromptCard";

/** 这几种再试一次可能就好，别的要回到程序里重来 */
const RETRIABLE: ConnectFailure[] = ["programUnavailable", "noAnswer", "unknown"];

function ConnectFlow() {
  const { t } = useI18n();
  const c = t.ui.programs.connect;
  const router = useRouter();
  const query = useSearchParams();
  const request = query.get("request") ?? "";
  const refused = failedParam(query.get("failed"));
  const user = useAuthStore((s) => s.user);
  const hydrated = useHydrated(); // 登录态在 localStorage 里，水合之前不知道是谁
  const step = useQuery(connectStepQuery(refused ? "" : request, hydrated ? user?.id : undefined));
  const [notice, setNotice] = useState<ConnectFailure | null>(null);
  const failure = refused ?? (request === "" ? "expired" : step.isError ? connectFailure(step.error) : null);
  const mustSignIn = hydrated && (failure === "signedOut" || (failure === null && !user));
  const leaving = step.data?.redirectUrl;

  useEffect(() => {
    if (mustSignIn) router.replace(paths.login(paths.connect(request)));
  }, [mustSignIn, router, request]);
  useEffect(() => {
    if (leaving) leaveTo(leaving);
  }, [leaving]);

  if (!hydrated) return null;
  if (mustSignIn) return <p className="mut">{c.signingIn}</p>;
  if (failure) {
    return (
      <>
        <h1>{c.failedTitle}</h1>
        <Note tone="crit" icon="alert">{c.failures[failure]}</Note>
        <span className="row wrap">
          {!refused && RETRIABLE.includes(failure) && <Btn variant="primary" disabled={step.isFetching} onClick={() => void step.refetch()}>{c.retry}</Btn>}
          <Btn href={paths.home()}>{t.ui.login.callback.backHome}</Btn>
        </span>
      </>
    );
  }
  if (step.data?.prompt) {
    const askAgain = (why: ConnectFailure) => {
      setNotice(why);
      void step.refetch();
    };
    return <ConnectPromptCard key={step.data.prompt.ticket} prompt={step.data.prompt} request={request} notice={notice} askAgain={askAgain} />;
  }
  return <p className="mut">{leaving ? c.leavingBack : c.checking}</p>;
}

export default function ConnectPage() {
  return (
    <main className="c12 login connect">
      <Brand />
      <section className="card pad">
        <Suspense>
          <ConnectFlow />
        </Suspense>
      </section>
    </main>
  );
}
