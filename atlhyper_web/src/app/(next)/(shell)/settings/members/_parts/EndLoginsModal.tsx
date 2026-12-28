"use client";

/** 退出一个用外部账号登录的成员的全部登录（怀疑被盗时用；他没有密码可以收回）。没做干净时留在这里，再点一次 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import type { UserListItem } from "@/types/auth";
import { userWriteFailure } from "@/lib/user-input";
import { endUserLoginsMutation } from "@/queries/admin";
import { fill } from "@/ui/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Note } from "@/ui/primitives/layout";

export function EndLoginsModal({ user, onClose }: { user: UserListItem; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const end = useMutation(endUserLoginsMutation());
  const submit = () =>
    end.mutate(user.id, {
      onSuccess: ({ endedSessions, programsKept }) => {
        if (programsKept) return;
        toast(fill(m.loginsEnded, { n: endedSessions }));
        onClose();
      },
    });
  return (
    <ConfirmModal danger title={fill(m.endLoginsTitle, { name: user.name })} confirm={m.endAll} pending={end.isPending} onClose={onClose} onConfirm={submit}>
      <p className="sm mut">{m.endLoginsBody}</p>
      {end.data?.programsKept && <Note tone="warn" icon="alert">{m.failures.programsKept}</Note>}
      {end.isError && <Note tone="warn" icon="alert">{m.failures[userWriteFailure(end.error)]}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </ConfirmModal>
  );
}
