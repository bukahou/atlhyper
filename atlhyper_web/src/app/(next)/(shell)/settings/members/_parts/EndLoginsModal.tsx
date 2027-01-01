"use client";

/** 退出一个成员的全部登录（怀疑被盗时用）。没做干净时留在这里，再点一次 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import type { MemberListItem } from "@/types/auth";
import { memberWriteFailure } from "@/lib/members/member-input";
import { memberLabel } from "@/lib/members/member-label";
import { endUserLoginsMutation } from "@/queries/admin";
import { useProviderName } from "@/ui/account/useProviderName";
import { fill } from "@/lib/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Note } from "@/ui/primitives/layout";

export function EndLoginsModal({ member, onClose }: { member: MemberListItem; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const providerName = useProviderName(member.kind === "social");
  const end = useMutation(endUserLoginsMutation());
  const submit = () =>
    end.mutate(member.id, {
      onSuccess: ({ endedSessions, programsKept }) => {
        if (programsKept) return;
        toast(fill(m.loginsEnded, { n: endedSessions }));
        onClose();
      },
    });
  return (
    <ConfirmModal danger title={fill(m.endLoginsTitle, { name: memberLabel(member).name })} confirm={m.endAll} pending={end.isPending} onClose={onClose} onConfirm={submit}>
      <p className="sm mut">{m.endLoginsBody}</p>
      <p className="sm mut">{member.kind === "social" ? fill(m.endLoginsExternal, { provider: providerName(member.upstream) }) : m.endLoginsPassword}</p>
      {end.data?.programsKept && <Note tone="warn" icon="alert">{m.failures.programsKept}</Note>}
      {end.isError && <Note tone="warn" icon="alert">{m.failures[memberWriteFailure(end.error)]}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </ConfirmModal>
  );
}
