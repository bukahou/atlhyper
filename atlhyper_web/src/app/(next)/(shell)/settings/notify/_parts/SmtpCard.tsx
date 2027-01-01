"use client";

/**
 * 发件设置：邮件接收人与登录的验证码共用。没配时写明哪几件事做不了；最近给成员寄的信寄成没有列在下面（配错了不会静静地坏掉）。
 * 验证码从它寄出去，所以只有管理员能改（mail.manage），别的人看得到、写明为什么改不了；由部署配置给的谁都只能看。
 */
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import type { AccountMail, NotifySMTP } from "@/types/notify";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Kv, Note } from "@/ui/primitives/layout";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { LockedAction } from "@/ui/states/Locked";

export function SmtpCard({ smtp, real, onEdit }: { smtp: NotifySMTP; real: boolean; onEdit: (smtp: NotifySMTP) => void }) {
  const { t } = useI18n();
  const n = t.notifications.smtp;
  const u = t.ui.notify;
  const mayEdit = useCan()("mail.manage") && real;
  const edit = smtp.configured ? u.modify : n.configure;
  return (
    <Card title={n.title} aside={<span>{u.smtpAside}</span>}>
      <CardBody>
        <div className="row wrap" style={{ alignItems: "flex-start" }}>
          <div className="grow col" style={{ gap: 10 }}>
            {smtp.configured ? (
              <>
                <Kv
                  rows={[
                    [u.smtpServer, <span className="mono" key="s">{smtp.host}<wbr />{`:${smtp.port} · ${smtp.tls ? "TLS" : n.tlsOff}`}</span>],
                    [n.fromAddress, <span className="mono" key="f">{smtp.fromAddress || fill(n.fromAddressUsesAccount, { user: smtp.user })}</span>],
                    smtp.fromDeployment
                      ? [u.smtpDeployedAccountLabel, <span className="mut2" key="p">{u.smtpDeployedAccount}</span>]
                      : [n.password, <span className="mut2" key="p">{smtp.passwordConfigured ? u.secretKept : n.passwordNotConfigured}</span>],
                  ]}
                />
                <p className="sm mut">{u.smtpForCodes}</p>
              </>
            ) : (
              <>
                <Note tone="warn" icon="alert">{u.smtpMissingCodes}</Note>
                <p className="sm mut">{n.notConfiguredHint}</p>
              </>
            )}
            {smtp.fromDeployment ? <p className="sm mut">{u.smtpDeployed}</p> : !mayEdit && <p className="sm mut">{u.smtpAdminsOnly}</p>}
          </div>
          {!smtp.fromDeployment && (mayEdit ? <Btn small onClick={() => onEdit(smtp)}>{edit}</Btn> : <LockedAction need="mail.manage">{edit}</LockedAction>)}
        </div>
        <RecentMails mails={smtp.accountMails} />
      </CardBody>
    </Card>
  );
}

function RecentMails({ mails }: { mails: AccountMail[] }) {
  const { t } = useI18n();
  const a = t.ui.notify.accountMails;
  const now = useNow(60_000);
  const { shown, more } = useFirstRows(mails, 3);
  return (
    <section className="account-mails">
      <h3>{a.title}</h3>
      {mails.length === 0 && <p className="sm mut2">{a.none}</p>}
      <ul>
        {shown.map((mail, i) => (
          <li key={`${mail.sentAt}-${i}`}>
            <span className="mut2 num">{shortDateTime(mail.sentAt, now)}</span>
            <span>{a.kinds[mail.kind]}</span>
            <span className={mail.status === "failed" ? "t-warn" : "mut2"}>{[a.status[mail.status], a.errors[mail.errorKind]].filter(Boolean).join(t.ui.join.colon)}</span>
          </li>
        ))}
      </ul>
      {more}
    </section>
  );
}
