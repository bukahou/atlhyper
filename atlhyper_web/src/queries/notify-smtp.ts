/**
 * 通知设置页的取数与写操作描述：全局发件设置（邮件接收人共用的 SMTP）
 *
 * 约定同 notify.ts。SMTP 密码只写不读：接口不返回，这里也不让明文留在查询缓存或 mutation 缓存里
 * （做法与接收人的 Webhook 地址相同，见 notify-routing.ts）。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getNotifySMTP, updateNotifySMTP } from "@/api/notify";
import { viewErrorCode } from "@/lib/view-error";
import { useAuthStore } from "@/store/authStore";
import type { NotifySMTPBody, NotifySMTPSettings } from "@/types/notify";
import { adminKeys, notifyKeys, sessionKeys } from "./keys";

/** 全局发件设置。只有人改它才会变，不轮询；密码不回显，只有「是否已配置」 */
export function notifySMTPQuery(canManageNotifications: boolean) {
  return queryOptions({
    queryKey: notifyKeys.smtp(),
    queryFn: async ({ signal }) => (await getNotifySMTP(signal)).data.data,
    enabled: canManageNotifications,
  });
}

export interface NotifySMTPSave {
  /** 不含密码的部分 */
  settings: NotifySMTPSettings;
  /**
   * 取密码明文；取到空串 = 保持原值。只在发请求的那一刻被调用一次。
   * 用 lib/notify/notify-receiver-input 的 sealCredential 生成：取过即清空。
   */
  takePassword: () => string;
}

/** 拼请求体：只挑契约里的五项（调用方传来的对象可能带着 configured 之类的只读字段） */
function smtpRequestBody(settings: NotifySMTPSettings, password: string): NotifySMTPBody {
  const { host, port, user, tls, fromAddress } = settings;
  return { host, port, user, tls, fromAddress, password };
}

/**
 * 保存全局发件设置；返回保存后的设置（不含密码）。第一次保存没填密码时后端返回 400，错误原样抛给调用方。
 *
 * ⛔ 密码明文不直接作为 mutation 的参数（理由同 saveNotifyReceiverMutation）。
 * 接口带回了保存后的设置，里面没有密码：直接换进缓存，不必再请求一次。
 * 登录的验证码也用它寄：能不能寄、成员页能不能给注册链接、自己改密码凭什么，都跟着变，一起重取。
 */
export function saveNotifySMTPMutation() {
  return mutationOptions({
    mutationFn: async ({ settings, takePassword }: NotifySMTPSave) =>
      (await updateNotifySMTP(smtpRequestBody(settings, takePassword()))).data.data,
    onSuccess: (saved, _save, _onMutateResult, context) => {
      context.client.setQueryData(notifyKeys.smtp(), saved);
      void context.client.invalidateQueries({ queryKey: sessionKeys.accountRules() });
      void context.client.invalidateQueries({ queryKey: adminKeys.users() });
      void useAuthStore.getState().refreshMe();
    },
    // 主控换成了由部署配置给（网页上改不了）：手上这一份是旧的，重取
    onError: (error, _save, _onMutateResult, context) => {
      if (viewErrorCode(error) === "mail_server_deployed") void context.client.invalidateQueries({ queryKey: notifyKeys.smtp() });
    },
  });
}
