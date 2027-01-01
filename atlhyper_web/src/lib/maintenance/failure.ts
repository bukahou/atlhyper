/** 维护时段的写操作没成功时给人看的一句：按状态码选句子；哪一项不合规（400）照后端给的字段与代码写，叫法与通知设置共用 */
import { notifyFailureText, notifyWriteFailure, type NotifyProblemCopy, type NotifyWriteFailure } from "@/lib/notify/notify-failure";

export function maintenanceFailureText(error: unknown, messages: Record<NotifyWriteFailure, string>, problems: NotifyProblemCopy, paren: string): string {
  const failure = notifyWriteFailure(error);
  return failure === "invalidInput" ? notifyFailureText(error, { ...problems, ...messages }, paren) : messages[failure];
}
