"use client";

/**
 * 各种通知渠道在这一页上的样子：叫什么、表单里填什么、清单里写发到哪。规格里有几种就要写几种，少写一种过不了类型检查。
 * 要加一种：在这里添一份，notify-receiver-form.ts、notify-receiver-input.ts 里各添一个 case。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { emailValidator } from "@/lib/notify/email";
import type { ReceiverFormDraft } from "@/lib/notify/notify-receiver-form";
import type { Translations } from "@/types/i18n";
import type { NotifyReceiver, NotifyReceiverType } from "@/types/notify";
import { Field } from "@/ui/primitives/layout";
import { ListInput } from "@/ui/primitives/ListInput";

interface FieldsProps {
  draft: ReceiverFormDraft;
  /** 正在改的那一个；新建时为 null */
  editing: NotifyReceiver | null;
  onChange: (part: Partial<ReceiverFormDraft>) => void;
}

interface ReceiverChannel {
  name: (t: Translations) => string;
  /** 表单里只有它要填的 */
  Fields: (props: FieldsProps) => ReactNode;
  /** 清单里「发到哪」那一格 */
  target: (receiver: NotifyReceiver, t: Translations) => ReactNode;
}

function SlackFields({ draft, editing, onChange }: FieldsProps) {
  const n = useI18n().t.notifications.receivers;
  return (
    <Field label={n.webhookUrl} hint={editing?.slack?.webhookConfigured ? n.credentialKeepHint : n.webhookUrlHint}>
      <input className="input" type="password" autoComplete="off" value={draft.webhookUrl} placeholder="https://hooks.slack.com/services/…" onChange={(e) => onChange({ webhookUrl: e.target.value })} />
    </Field>
  );
}

function EmailFields({ draft, onChange }: FieldsProps) {
  const n = useI18n().t.notifications.receivers;
  return (
    <>
      <ListInput label={n.recipients} values={draft.recipients} onChange={(recipients) => onChange({ recipients })} placeholder={n.recipientsPlaceholder} validate={emailValidator} invalidText={n.tagInputInvalidFormat} duplicateText={n.tagInputDuplicate} />
      <p className="sm mut">{n.emailSenderHint}</p>
    </>
  );
}

/** 先后就是表单里选哪一种的先后 */
export const RECEIVER_CHANNELS: Record<NotifyReceiverType, ReceiverChannel> = {
  slack: {
    name: (t) => t.notifications.receivers.typeSlack,
    Fields: SlackFields,
    target: (r, t) => <span className="mut2">{r.slack?.webhookConfigured ? t.ui.notify.webhookKept : t.notifications.receivers.webhookNotConfigured}</span>,
  },
  email: {
    name: (t) => t.notifications.receivers.typeEmail,
    Fields: EmailFields,
    target: (r) => <span className="mono">{(r.email?.toAddresses ?? []).join(", ")}</span>,
  },
};

export const RECEIVER_TYPES = Object.keys(RECEIVER_CHANNELS) as NotifyReceiverType[];
