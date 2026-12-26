"use client";

import { useQuery, useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { notifyReceiversQuery, testNotifyReceiverMutation, saveNotifyReceiverMutation } from "@/queries/notify-routing";
import { notifySMTPQuery } from "@/queries/notify-smtp";
import { receiverSettingsOf, sealCredential } from "@/lib/notify-receiver-input";
import { notifyFailureText } from "@/lib/notify-failure";
import type { NotifyReceiver, NotifySMTP } from "@/types/notify";
import { MOCK_NOTIFY_RECEIVERS, MOCK_NOTIFY_SMTP } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Switch } from "@/ui/primitives/basic";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import type { Mode } from "./mode";

export function ReceiversTab({ mode, onEdit, onEditSmtp, onDelete }: { mode: Mode; onEdit: (r: NotifyReceiver) => void; onEditSmtp: (smtp: NotifySMTP) => void; onDelete: (r: NotifyReceiver) => void }) {
  const real = mode === "real";
  const smtp = useQuery(notifySMTPQuery(real));
  const receivers = useQuery(notifyReceiversQuery(real));
  if (!real) return <ReceiversView smtp={MOCK_NOTIFY_SMTP} receivers={MOCK_NOTIFY_RECEIVERS} real={false} onEdit={onEdit} onEditSmtp={onEditSmtp} onDelete={onDelete} />;
  return (
    <QueryBlock query={smtp}>
      {(s) => (
        <QueryBlock query={receivers}>
          {(list) => <ReceiversView smtp={s} receivers={list} real onEdit={onEdit} onEditSmtp={onEditSmtp} onDelete={onDelete} />}
        </QueryBlock>
      )}
    </QueryBlock>
  );
}

function ReceiversView({ smtp, receivers, real, onEdit, onEditSmtp, onDelete }: { smtp: NotifySMTP; receivers: NotifyReceiver[]; real: boolean; onEdit: (r: NotifyReceiver) => void; onEditSmtp: (smtp: NotifySMTP) => void; onDelete: (r: NotifyReceiver) => void }) {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const now = useNow(60_000);
  const test = useMutation(testNotifyReceiverMutation());
  const save = useMutation(saveNotifyReceiverMutation());
  const failure = (e: unknown) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors, t.ui.join.paren)}`);

  const toggle = (r: NotifyReceiver, enabled: boolean) =>
    save.mutate(
      { receiverId: r.id, settings: { ...receiverSettingsOf(r), enabled }, takeCredential: sealCredential("") },
      { onSuccess: () => toast(n.receivers.updatedToast), onError: failure },
    );

  return (
    <>
      <Card title={n.smtp.title} aside={<span>{u.smtpAside}</span>}>
        <CardBody className="row wrap">
          <div className="grow">
            {smtp.configured ? (
              <Kv
                rows={[
                  [u.smtpServer, <span className="mono" key="s">{smtp.host}<wbr />{`:${smtp.port} · ${smtp.tls ? "TLS" : n.smtp.tlsOff}`}</span>],
                  [n.smtp.fromAddress, <span className="mono" key="f">{smtp.fromAddress || fill(n.smtp.fromAddressUsesAccount, { user: smtp.user })}</span>],
                  [n.smtp.password, <span className="mut2" key="p">{smtp.passwordConfigured ? u.secretKept : n.smtp.passwordNotConfigured}</span>],
                ]}
              />
            ) : (
              <p className="sm mut">{n.smtp.notConfigured}{t.ui.join.stop + t.ui.join.sentence}{n.smtp.notConfiguredHint}</p>
            )}
          </div>
          {real ? <Btn small onClick={() => onEditSmtp(smtp)}>{smtp.configured ? u.modify : n.smtp.configure}</Btn> : <LockedAction need="notify.manage">{u.modify}</LockedAction>}
        </CardBody>
      </Card>
      <Card title={u.receivers} aside={<span>{fill(u.count, { n: receivers.length })}</span>}>
        {receivers.length === 0 ? (
          <div className="empty">{n.receivers.empty}{t.ui.join.stop + t.ui.join.sentence}{n.receivers.emptyHint}</div>
        ) : (
          <Table
            label={u.receivers}
            dense
            columns={[
              // 类型写在名字下面：单独一列时最右边的按钮要横着滚才看得到
              { key: "name", header: `${n.receivers.name} · ${n.receivers.type}`, width: "minmax(110px,1fr)", wrap: true },
              { key: "target", header: n.receivers.target, width: "minmax(150px,1.3fr)", wrap: true },
              { key: "enabled", header: n.receivers.enabled, width: "50px" },
              { key: "last", header: u.lastDelivery, width: "minmax(150px,1.3fr)", wrap: true },
              { key: "ops", header: "", width: "minmax(214px,auto)", align: "right" },
            ]}
            rows={receivers.map((r) => ({
              key: String(r.id),
              cells: {
                name: (
                  <span className="stack">
                    <b className="w5">{r.name}</b>
                    <span className="sm mut2">{r.type === "slack" ? n.receivers.typeSlack : n.receivers.typeEmail}</span>
                  </span>
                ),
                target:
                  r.type === "slack" ? (
                    <span className="mut2">{r.slack?.webhookConfigured ? u.webhookKept : n.receivers.webhookNotConfigured}</span>
                  ) : (
                    <span className="mono">{(r.email?.toAddresses ?? []).join(", ")}</span>
                  ),
                enabled: <Switch on={r.enabled} label={r.enabled ? t.ui.common.enabled : t.ui.common.disabled} onChange={real ? (v) => toggle(r, v) : undefined} />,
                last: r.lastDelivery ? (
                  <span className={r.lastDelivery.status === "failed" || r.lastDelivery.status === "abandoned" ? "t-warn" : "mut2"}>
                    {[shortDateTime(r.lastDelivery.at, now), n.deliveries.statusLabel[r.lastDelivery.status], r.lastDelivery.errorKind ? u.errorKinds[r.lastDelivery.errorKind] : ""].filter(Boolean).join(" · ")}
                  </span>
                ) : (
                  <span className="mut2">{u.neverSent}</span>
                ),
                ops: real ? (
                  <span className="row" style={{ justifyContent: "flex-end" }}>
                    <Btn small onClick={() => test.mutate(r.id, { onSuccess: () => toast(n.receivers.testSent), onError: failure })}>{n.receivers.test}</Btn>
                    <Btn small onClick={() => onEdit(r)}>{t.ui.common.edit}</Btn>
                    <Btn small variant="ghost" onClick={() => onDelete(r)}>{t.ui.common.delete}</Btn>
                  </span>
                ) : (
                  <span className="row" style={{ justifyContent: "flex-end" }}>
                    <LockedAction need="notify.manage">{n.receivers.test}</LockedAction>
                    <LockedAction need="notify.manage">{t.ui.common.edit}</LockedAction>
                  </span>
                ),
              },
            }))}
          />
        )}
      </Card>
    </>
  );
}
