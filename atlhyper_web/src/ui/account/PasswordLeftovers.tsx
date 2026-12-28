"use client";

/**
 * 密码换好了，但以前的登录没退出成、或连着的外部程序没断干净：照实说，再试一次的按钮留在这里。
 * 登录没退出成时先说它（再退一次会连外部程序一起断）；两样都做好了什么都不显示
 */
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { endOtherLoginsMutation } from "@/queries/programs";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { ProgramsKeptNote } from "./ProgramsKeptNote";

export function PasswordLeftovers({ sessionsKept, programsKept }: { sessionsKept: boolean; programsKept: boolean }) {
  const { t } = useI18n();
  const s = t.ui.account.sessionsKept;
  const end = useMutation(endOtherLoginsMutation());
  if (!sessionsKept) return programsKept ? <ProgramsKeptNote /> : null;
  if (end.isSuccess)
    return (
      <>
        <Note icon="check">{s.done}</Note>
        {end.data.programsKept && <ProgramsKeptNote />}
      </>
    );
  return (
    <>
      <Note tone="warn" icon="alert">{end.isError ? s.still : s.kept}</Note>
      <span>
        <Btn variant="primary" disabled={end.isPending} onClick={() => end.mutate()}>{end.isPending ? t.ui.common.working : s.again}</Btn>
      </span>
    </>
  );
}
