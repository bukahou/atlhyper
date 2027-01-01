"use client";

/** 改自己的名字。规则只在后端：不合格时照它给的原因与参数说 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { fieldProblemOf } from "@/lib/field-problem";
import { renameOwnAccountMutation } from "@/queries/session";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { fill } from "@/lib/format/template";
import { Field } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function RenameModal({ current, onClose }: { current: string; onClose: () => void }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const [name, setName] = useState(current);
  const rename = useMutation(renameOwnAccountMutation());
  const rejected = rename.isError ? fieldProblemOf(rename.error) : null;
  const problem = rejected && a.nameProblems[rejected.problem];
  const submit = () => {
    if (name.trim() === "" || rename.isPending) return;
    rename.mutate(name.trim(), {
      onSuccess: () => {
        toast(a.renamed);
        onClose();
      },
    });
  };
  return (
    <Modal title={a.renameTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={rename.isPending} disabled={name.trim() === ""} />}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <Field label={a.name} hint={problem ? <span className="field-error">{fill(problem, rejected.params as Record<string, string | number>)}</span> : undefined}>
          <input className="input" autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
      </form>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {rename.isError && !problem && <AccountFailureNote error={rename.error} />}
    </Modal>
  );
}
