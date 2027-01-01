"use client";

/**
 * 「先确认是你本人」的小窗。用密码登录的再输一次密码；用外部账号登录的要离开这一页去那边走一趟（离开前由 onLeave 留下正在做的事）。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { components } from "@/types/api.gen";
import { useI18n } from "@/i18n/context";
import { authProvidersQuery, confirmIdentityMutation, externalLoginURL } from "@/queries/session";
import { fill } from "@/lib/format/template";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { AccountFailureNote } from "./AccountFailureNote";

type Need = components["schemas"]["ReauthFailure"];

export function ReauthModal({ need, returnTo, onLeave, onAnswer }: { need: Need; returnTo: string; onLeave: () => void; onAnswer: (confirmed: boolean) => void }) {
  return need.method === "external" ? (
    <ExternalReauth provider={need.provider ?? ""} returnTo={returnTo} onLeave={onLeave} onCancel={() => onAnswer(false)} />
  ) : (
    <PasswordReauth onAnswer={onAnswer} />
  );
}

function PasswordReauth({ onAnswer }: { onAnswer: (confirmed: boolean) => void }) {
  const { t } = useI18n();
  const r = t.ui.account.reauth;
  const [password, setPassword] = useState("");
  const confirm = useMutation(confirmIdentityMutation());
  const submit = () => {
    if (password === "" || confirm.isPending) return;
    confirm.mutate(password, { onSuccess: () => onAnswer(true), onError: () => setPassword("") });
  };
  return (
    <Modal title={r.title} onClose={() => onAnswer(false)} footer={<ModalActions onCancel={() => onAnswer(false)} onConfirm={submit} confirm={r.confirm} pending={confirm.isPending} disabled={password === ""} />}>
      <p className="sm mut">{r.body}</p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <Field label={r.password}>
          <input className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
      </form>
      {confirm.isError && <AccountFailureNote error={confirm.error} />}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}

function ExternalReauth({ provider, returnTo, onLeave, onCancel }: { provider: string; returnTo: string; onLeave: () => void; onCancel: () => void }) {
  const { t } = useI18n();
  const r = t.ui.account.reauth;
  const providers = useQuery(authProvidersQuery());
  const found = providers.data?.find((p) => p.id === provider);
  const go = () => {
    onLeave();
    window.location.assign(externalLoginURL(provider, returnTo));
  };
  return (
    <Modal
      title={r.title}
      onClose={onCancel}
      footer={<ModalActions onCancel={onCancel} onConfirm={go} confirm={fill(r.goExternal, { name: found?.displayName ?? provider })} disabled={!found?.available} />}
    >
      <p className="sm mut">{r.body}</p>
      {found && <p className="sm">{fill(r.external, { name: found.displayName })}</p>}
      {found && !found.available && <Note tone="warn">{fill(t.ui.login.unavailable, { name: found.displayName })}</Note>}
      {providers.data && !found && <Note tone="warn">{r.noProvider}</Note>}
    </Modal>
  );
}
