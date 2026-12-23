"use client";

/**
 * 签发令牌：填名称与有效期 → 签发 → 同一个弹窗换成「只显示一次」的令牌。
 * 明文只经回调进本组件的状态，关掉即丢弃（不进查询缓存）。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceAccountView } from "@/api/service-accounts";
import { useI18n } from "@/i18n/context";
import { issueAPITokenMutation } from "@/queries/service-accounts";
import { API_TOKEN_NAME_MAX_CHARS, parseExpiryDays, serviceAccountFailure, tokenRequestProblem } from "@/lib/service-account-input";
import { fill } from "@/ui/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { TokenOnceModal } from "@/ui/overlays/TokenOnceModal";

export function IssueTokenModal({ account, maxExpiresInDays, defaultExpiresInDays, onClose }: { account: ServiceAccountView; maxExpiresInDays: number; defaultExpiresInDays: number; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.serviceAccounts;
  const [name, setName] = useState("");
  const [expiry, setExpiry] = useState<"days" | "never">("days");
  const [daysText, setDaysText] = useState(String(defaultExpiresInDays));
  const [touched, setTouched] = useState(false);
  const [token, setToken] = useState<string | null>(null);
  const issue = useMutation(issueAPITokenMutation());
  const days = expiry === "never" ? null : parseExpiryDays(daysText);
  const problem = tokenRequestProblem(name, days, maxExpiresInDays);

  if (token !== null) {
    return (
      <TokenOnceModal
        title={t.ui.members.tokenOnceTitle}
        subject={<>{s.issueFor + t.ui.join.colon}<span className="mono">{account.name}</span></>}
        token={token}
        usage={s.tokenUsageHint}
        onClose={onClose}
      />
    );
  }
  const submit = () => {
    setTouched(true);
    if (problem) return;
    issue.mutate(
      { accountId: account.id, request: days === null ? { name: name.trim() } : { name: name.trim(), expiresInDays: days }, deliverToken: setToken },
      { onError: (e) => toast(`${t.ui.common.failedPrefix}${s.errors[serviceAccountFailure(e, "issue")]}`) },
    );
  };
  return (
    <Modal title={s.issueTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={s.issueToken} pending={issue.isPending} />}>
      <p className="sm mut">{s.issueFor + t.ui.join.colon}<span className="mono">{account.name}</span></p>
      <Field label={s.tokenName} hint={fill(s.tokenNameHint, { max: API_TOKEN_NAME_MAX_CHARS })}>
        <input className="input" value={name} maxLength={API_TOKEN_NAME_MAX_CHARS} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={s.expiry} hint={expiry === "days" ? fill(s.expiryDaysHint, { max: maxExpiresInDays }) : undefined}>
        <Seg label={s.expiry} value={expiry} onChange={setExpiry} options={[{ value: "days", label: s.expiryDays }, { value: "never", label: s.expiryNever }]} />
        {expiry === "days" && <input className="input num" inputMode="numeric" value={daysText} onChange={(e) => setDaysText(e.target.value)} aria-label={s.expiryDays} />}
      </Field>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && problem && <Note tone="crit">{fill(s.errors[problem], { max: problem === "expiryRange" ? maxExpiresInDays : API_TOKEN_NAME_MAX_CHARS })}</Note>}
    </Modal>
  );
}
