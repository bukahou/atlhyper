"use client";

/**
 * 刚发出来的设定码：给一条能直接打开的地址，另写着账号与码（打不开地址时用）。只显示这一次：
 * 只在调用方的本地状态里，关掉即丢弃；不进查询缓存、不进存储、不打日志。只能点底部按钮关。
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { endUserLoginsMutation, type SetupCode } from "@/queries/admin";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Note } from "@/ui/primitives/layout";
import { Modal } from "@/ui/overlays/Modal";

/** 没配对外地址时后端只给路径：补上现在这个页面的 */
const absolute = (link: string) => new URL(link, window.location.origin).href;

/** 按「怀疑被盗」重置了，但他以前的登录没退出成：在这里再退一次（会连外部程序一起断），不用重新发码 */
function EndedAgain({ userId }: { userId: number }) {
  const { t } = useI18n();
  const c = t.ui.members.setupCode;
  const end = useMutation(endUserLoginsMutation());
  if (end.isSuccess)
    return (
      <>
        <Note icon="check">{c.endedNow}</Note>
        {end.data.programsKept && <Note tone="warn" icon="alert">{c.programsKept}</Note>}
      </>
    );
  return (
    <>
      <Note tone="warn" icon="alert">{end.isError ? c.sessionsStillKept : c.sessionsKept}</Note>
      <span>
        <Btn disabled={end.isPending} onClick={() => end.mutate(userId)}>{end.isPending ? t.ui.common.working : c.endAgain}</Btn>
      </span>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </>
  );
}

export function SetupCodeModal({ title, name, userId, code, onClose }: { title: string; name: string; /** 重置的是谁；刚建的号没有登录要退，不给 */ userId?: number; code: SetupCode; onClose: () => void }) {
  const { t } = useI18n();
  const c = t.ui.members.setupCode;
  const now = useNow();
  const rules = useQuery(accountRulesQuery()).data;
  return (
    <Modal sticky title={title} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{c.close}</Btn>}>
      <Note tone="crit" icon="alert">{c.warning}</Note>
      {code.sessionsKept && userId !== undefined ? <EndedAgain userId={userId} /> : code.programsKept && <Note tone="warn" icon="alert">{c.programsKept}</Note>}
      {code.endedSessions > 0 && <p className="sm">{fill(c.ended, { n: code.endedSessions })}</p>}
      <p className="sm mut">{fill(c.subject, { name })}</p>
      <CopyLine text={absolute(code.link)} failed={c.copyFailed} />
      <p className="sm mut">{fill(c.parts, { username: code.username })}</p>
      <code className="token">{code.code}</code>
      {rules && <p className="sm mut">{fill(c.expires, { hours: rules.setupCodeHours, time: shortDateTime(code.expiresAt, now) })}</p>}
    </Modal>
  );
}
