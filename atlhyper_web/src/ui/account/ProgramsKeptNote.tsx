"use client";

/** 密码换好了、以前连着的外部程序没断干净：照实说，重试的按钮留在这里（它们可能已经不在「已连接的程序」里了） */
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { disconnectAllProgramsMutation } from "@/queries/programs";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";

export function ProgramsKeptNote() {
  const { t } = useI18n();
  const p = t.ui.programs.afterPassword;
  const cut = useMutation(disconnectAllProgramsMutation());
  if (cut.isSuccess) return <Note icon="check">{p.done}</Note>;
  return (
    <>
      <Note tone="warn" icon="alert">{cut.isError ? p.stillKept : p.kept}</Note>
      <span>
        <Btn variant="primary" disabled={cut.isPending} onClick={() => cut.mutate()}>{cut.isPending ? t.ui.common.working : p.disconnectAll}</Btn>
      </span>
    </>
  );
}
