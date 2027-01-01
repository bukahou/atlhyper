"use client";

/**
 * GitHub App 装完后的回跳页：地址固定为 /auth/github/callback（GitHub App 设置里登记的回调不变）。
 * 把 installation 交给主控登记（只做一次），成功回到设置 · 代码来源的「GitHub」页签；失败说一句并给回去的按钮（原因只进控制台）。
 */
import { Suspense, useEffect, useRef } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { completeGitHubInstallationMutation } from "@/queries/github";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths } from "@/lib/paths";

function GitHubCallback() {
  const { t } = useI18n();
  const c = t.ui.github.callback;
  const router = useRouter();
  const params = useSearchParams();
  const called = useRef(false);
  const { mutate, isError } = useMutation(completeGitHubInstallationMutation());

  useEffect(() => {
    if (called.current) return;
    called.current = true;
    const installationId = params.get("installation_id");
    if (!installationId) {
      router.replace(paths.codeSettings("github"));
      return;
    }
    mutate(
      { installationId: Number(installationId), setupAction: params.get("setup_action") || "install" },
      {
        onSuccess: () => router.replace(paths.codeSettings("github")),
        onError: (err) => console.error("GitHub App 安装回跳登记失败", err),
      },
    );
  }, [params, router, mutate]);

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        {isError ? (
          <>
            <Note tone="crit" icon="alert">{c.failed}</Note>
            <Btn href={paths.codeSettings("github")}>{c.back}</Btn>
          </>
        ) : (
          <p className="mut">{c.connecting}</p>
        )}
      </section>
    </main>
  );
}

export default function GitHubCallbackPage() {
  return (
    <Suspense>
      <GitHubCallback />
    </Suspense>
  );
}
