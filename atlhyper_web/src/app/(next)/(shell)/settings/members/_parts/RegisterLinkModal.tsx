"use client";

/**
 * 没配发信时给一个人的注册链接。只显示这一次：只在调用方的本地状态里，关掉即丢弃；不进查询缓存、不进存储、不打日志。
 * 只能点底部按钮关。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import type { SetupCode } from "@/queries/admin";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Note } from "@/ui/primitives/layout";
import { Modal } from "@/ui/overlays/Modal";

/** 没配对外地址时后端只给路径：补上现在这个页面的 */
const absolute = (link: string) => new URL(link, window.location.origin).href;

export function RegisterLinkModal({ name, code, onClose }: { name: string; code: SetupCode; onClose: () => void }) {
  const { t } = useI18n();
  const l = t.ui.members.link;
  const now = useNow();
  const rules = useQuery(accountRulesQuery()).data;
  return (
    <Modal sticky title={l.title} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{l.close}</Btn>}>
      <Note tone="crit" icon="alert">{l.warning}</Note>
      <p className="sm mut">{fill(l.subject, { name })}</p>
      <CopyLine text={absolute(code.link)} failed={l.copyFailed} />
      {rules && <p className="sm mut">{fill(l.expires, { hours: rules.setupCodeHours, time: shortDateTime(code.expiresAt, now) })}</p>}
    </Modal>
  );
}
