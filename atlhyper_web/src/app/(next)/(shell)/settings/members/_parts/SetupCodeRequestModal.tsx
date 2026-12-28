"use client";

/** 给一个本地账号发设定码之前：没设过密码的直接给；设过的要说清是「忘了密码」还是「怀疑被盗」（后者旧密码马上作废、退出他的全部登录） */
import { useState } from "react";
import { useI18n } from "@/i18n/context";
import type { UserListItem } from "@/types/auth";
import { fill } from "@/ui/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function SetupCodeRequestModal({ user, stolen: initial = false, pending, onIssue, onClose }: { user: UserListItem; stolen?: boolean; pending: boolean; onIssue: (stolen: boolean) => void; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const [stolen, setStolen] = useState(initial);
  return (
    <Modal
      title={fill(user.passwordSet ? m.resetTitle : m.giveCodeTitle, { name: user.name })}
      onClose={onClose}
      footer={<ModalActions onCancel={onClose} onConfirm={() => onIssue(stolen)} confirm={m.issue} danger={stolen} pending={pending} />}
    >
      {user.passwordSet ? (
        <>
          <Field label={m.resetWhy}>
            <Seg label={m.resetWhy} value={stolen ? "stolen" : "forgotten"} onChange={(v) => setStolen(v === "stolen")} options={[{ value: "forgotten", label: m.forgotten }, { value: "stolen", label: m.stolen }]} />
          </Field>
          <p className="sm mut">{stolen ? m.stolenBody : m.forgottenBody}</p>
        </>
      ) : (
        <p className="sm mut">{m.giveCodeBody}</p>
      )}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
