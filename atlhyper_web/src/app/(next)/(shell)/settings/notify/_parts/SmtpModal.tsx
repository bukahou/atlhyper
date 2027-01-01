"use client";

/**
 * 发件设置：所有邮件接收人与登录的验证码共用。密码只写不读，已存过的留空 = 不改；换了服务器要重新填（规则在后端，没填时把原因写在密码那一项下面）。
 * 保存前接口会要求先确认是本人；要离开这一页去确认的，留下填过的、不留密码，回来写明要重新填
 */
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { saveNotifySMTPMutation } from "@/queries/notify-smtp";
import { smtpFormFromSaved, smtpFormProblems, smtpSettingsFromDraft, withoutPassword, type SmtpFormDraft } from "@/lib/notify/notify-smtp-form";
import { sealCredential } from "@/lib/notify/notify-receiver-input";
import { getSmtpPresets } from "@/lib/notify/smtp-presets";
import { fieldProblemOf } from "@/lib/field-problem";
import { notifyFailureReason, notifyFailureText } from "@/lib/notify/notify-failure";
import { viewErrorCode } from "@/lib/view-error";
import type { NotifySMTP } from "@/types/notify";
import type { Reauth } from "@/ui/account/useReauth";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

/** 填到一半的；retypePassword = 填过新密码，没有留下来 */
export interface SmtpDraft {
  form: SmtpFormDraft;
  retypePassword: boolean;
}

interface Props {
  saved: NotifySMTP;
  /** 确认身份回来接着填的；没有就照存着的填 */
  resumed?: SmtpDraft;
  guard: (action: () => Promise<unknown>, draft: SmtpDraft) => ReturnType<Reauth["guard"]>;
  onClose: () => void;
}

export function SmtpModal({ saved, resumed, guard, onClose }: Props) {
  const { t } = useI18n();
  const n = t.notifications.smtp;
  const presets = useMemo(() => getSmtpPresets(n.presets), [n.presets]);
  const [draft, setDraft] = useState(() => resumed?.form ?? smtpFormFromSaved(saved, presets.map((p) => p.value)));
  const [touched, setTouched] = useState(false);
  const save = useMutation(saveNotifySMTPMutation());
  const retype = resumed?.retypePassword === true && draft.password === "";
  const problems = smtpFormProblems(draft, saved.passwordConfigured || retype);
  const refused = save.isError && fieldProblemOf(save.error)?.field === "password" ? notifyFailureReason(save.error, t.notifications.errors) : "";
  const submit = () => {
    setTouched(true);
    if (retype || problems.length > 0 || save.isPending) return;
    void guard(
      () => save.mutateAsync({ settings: smtpSettingsFromDraft(draft), takePassword: sealCredential(draft.password) }),
      { form: withoutPassword(draft), retypePassword: draft.password !== "" },
    )
      .then((did) => {
        if (!did) return;
        toast(n.savedToast);
        onClose();
      })
      .catch((e: unknown) => {
        // 打开这个弹窗之后，主控换成了由部署配置给：再填也存不了
        const deployed = viewErrorCode(e) === "mail_server_deployed";
        toast(`${t.ui.common.failedPrefix}${deployed ? t.ui.states.viewErrors.mail_server_deployed : notifyFailureText(e, t.notifications.errors, t.ui.join.paren)}`);
        if (deployed) onClose();
      });
  };
  return (
    <Modal title={n.title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} />}>
      <div className="pform">
        <Field label={n.server}>
          <select
            className="input"
            value={draft.isCustomHost ? "__custom" : draft.host}
            onChange={(e) => {
              const v = e.target.value;
              if (v === "__custom") return setDraft({ ...draft, isCustomHost: true, host: "" });
              const p = presets.find((x) => x.value === v);
              setDraft({ ...draft, isCustomHost: false, host: v, port: p?.port ?? draft.port });
            }}
          >
            <option value="" disabled>{n.serverPlaceholder}</option>
            {presets.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
            <option value="__custom">{n.custom}</option>
          </select>
        </Field>
        <Field label={n.port} hint={n.portHint}>
          <input className="input" type="number" value={draft.port} onChange={(e) => setDraft({ ...draft, port: Number(e.target.value) })} />
        </Field>
      </div>
      {draft.isCustomHost && (
        <Field label={n.server}>
          <input className="input" value={draft.host} placeholder={n.customPlaceholder} onChange={(e) => setDraft({ ...draft, host: e.target.value })} />
        </Field>
      )}
      <Field label={n.tls}>
        <Seg label={n.tls} value={draft.tls ? "on" : "off"} onChange={(v) => setDraft({ ...draft, tls: v === "on" })} options={[{ value: "on", label: n.tlsOn }, { value: "off", label: n.tlsOff }]} />
      </Field>
      <Field label={n.account} hint={n.accountHint}>
        <input className="input" value={draft.user} onChange={(e) => setDraft({ ...draft, user: e.target.value })} />
      </Field>
      <Field label={n.password} hint={saved.passwordConfigured && !retype ? n.passwordKeepHint : undefined}>
        <input className="input" type="password" autoComplete="off" value={draft.password} placeholder={n.passwordPlaceholder} onChange={(e) => setDraft({ ...draft, password: e.target.value })} />
      </Field>
      {retype && <Note tone={touched ? "crit" : "warn"}>{t.ui.notify.smtpTypePasswordAgain}</Note>}
      {refused && <Note tone="crit">{refused}</Note>}
      <Field label={n.fromAddress} hint={n.fromAddressHint}>
        <input className="input" value={draft.fromAddress} placeholder={n.fromAddressPlaceholder} onChange={(e) => setDraft({ ...draft, fromAddress: e.target.value })} />
      </Field>
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => n.problems[p]).join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
