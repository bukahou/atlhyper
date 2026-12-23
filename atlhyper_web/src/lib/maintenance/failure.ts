/** 维护时段的写操作没成功时给人看的一句：按状态码选句子；哪一项不合规（400）只有后端知道，附上它给的原因 */
import { notifyFailureText, notifyWriteFailure, type NotifyWriteFailure } from "@/lib/notify-failure";

export function maintenanceFailureText(error: unknown, messages: Record<NotifyWriteFailure, string>, paren: string): string {
  const failure = notifyWriteFailure(error);
  return failure === "invalidInput" ? notifyFailureText(error, messages, paren) : messages[failure];
}
