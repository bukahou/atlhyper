/**
 * 接收人表单的草稿与校验（纯函数）
 *
 * 邮件接收人只填收件人：发件服务器、账号、密码是全局发件设置（见 ../email-form.ts）。
 */
import type { NotifyReceiverSettings } from "@/lib/notify/notify-receiver-input";
import type { NotifyReceiverProblemKey } from "@/types/i18n-notify";
import type { NotifyReceiver, NotifyReceiverType } from "@/types/notify";

/** 表单里正在编辑的接收人。两种类型的字段都留着：切换类型时已填的内容不丢 */
export interface ReceiverFormDraft {
  name: string;
  type: NotifyReceiverType;
  enabled: boolean;
  /** 只放用户新输入的 Webhook 地址：已存的不回显，留空 = 保持不变 */
  webhookUrl: string;
  /** 邮件收件人 */
  recipients: string[];
}

/** 用已有的接收人填表单；editing 为 null = 新建（默认 Slack、启用）。凭据恒为空 */
export function receiverFormFrom(editing: NotifyReceiver | null): ReceiverFormDraft {
  return {
    name: editing?.name ?? "",
    type: editing?.type ?? "slack",
    enabled: editing?.enabled ?? true,
    webhookUrl: "",
    recipients: editing?.email?.toAddresses ?? [],
  };
}

/**
 * 表单哪里不合规（空数组 = 合规）。
 *
 * Webhook 地址在新建时必填；编辑时已配置过就可以留空（保持原值）。
 */
export function receiverFormProblems(draft: ReceiverFormDraft, editing: NotifyReceiver | null): NotifyReceiverProblemKey[] {
  return [...(draft.name.trim() === "" ? (["nameRequired"] as const) : []), ...channelProblems(draft, editing)];
}

/** 这一种渠道自己要填的填了没有。每一种各写各的，规格里多出一种而这里没写时过不了类型检查 */
function channelProblems(draft: ReceiverFormDraft, editing: NotifyReceiver | null): NotifyReceiverProblemKey[] {
  switch (draft.type) {
    case "slack":
      return draft.webhookUrl.trim() === "" && editing?.slack?.webhookConfigured !== true ? ["webhookRequired"] : [];
    case "email":
      return draft.recipients.length === 0 ? ["recipientsRequired"] : [];
  }
}

/** 草稿里不含凭据的部分：交给保存接收人的 mutation */
export function receiverSettingsFromForm(draft: ReceiverFormDraft): NotifyReceiverSettings {
  const { type, enabled } = draft;
  const name = draft.name.trim();
  switch (type) {
    case "slack":
      return { name, type, enabled };
    case "email":
      return { name, type, enabled, email: { toAddresses: draft.recipients } };
  }
}
