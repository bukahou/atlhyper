"use client";

/**
 * 刚发出来的设定码：给一条能直接打开的地址，另写着账号与码（打不开地址时用）。只显示这一次：
 * 只在调用方的本地状态里，关掉即丢弃；不进查询缓存、不进存储、不打日志。只能点底部按钮关。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import type { SetupCode } from "@/queries/admin";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Modal } from "@/ui/overlays/Modal";

/** 没配对外地址时后端只给路径：补上现在这个页面的 */
const absolute = (link: string) => new URL(link, window.location.origin).href;

export function SetupCodeModal({ title, name, code, onClose }: { title: string; name: string; code: SetupCode; onClose: () => void }) {
  const { t } = useI18n();
  const c = t.ui.members.setupCode;
  const now = useNow();
  const rules = useQuery(accountRulesQuery()).data;
  const [copy, setCopy] = useState<"idle" | "copied" | "failed">("idle");
  const link = absolute(code.link);
  return (
    <Modal sticky title={title} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{c.close}</Btn>}>
      <Note tone="crit" icon="alert">{c.warning}</Note>
      {code.endedSessions > 0 && <p className="sm">{fill(c.ended, { n: code.endedSessions })}</p>}
      <p className="sm mut">{fill(c.subject, { name })}</p>
      <div className="row">
        <code className="token grow">{link}</code>
        <Btn small icon={copy === "copied" ? "check" : "copy"} onClick={() => navigator.clipboard.writeText(link).then(() => setCopy("copied"), () => setCopy("failed"))}>
          {copy === "copied" ? t.ui.common.copied : t.ui.common.copy}
        </Btn>
      </div>
      {copy === "failed" && <small className="field-error">{c.copyFailed}</small>}
      <p className="sm mut">{fill(c.parts, { username: code.username })}</p>
      <code className="token">{code.code}</code>
      {rules && <p className="sm mut">{fill(c.expires, { hours: rules.setupCodeHours, time: shortDateTime(code.expiresAt, now) })}</p>}
    </Modal>
  );
}
