"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { hasRawReason } from "@/lib/notify/notify-title";
import { useI18n } from "@/i18n/context";
import { notifyDeliveriesQuery } from "@/queries/notify";
import { NOTIFY_DELIVERY_STATUSES, type NotifyDelivery, type NotifyDeliveryStatus } from "@/types/notify";
import { MOCK_NOTIFY_DELIVERIES } from "@/mock/notify";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, UiLink } from "@/ui/primitives/basic";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/lib/paths";
import type { Mode } from "./mode";
import { useDeliveryTitle } from "@/ui/settings/delivery-title";
import { deliveryKindText } from "@/lib/notify/notify-title";
import { DeliveryMessage } from "./DeliveryMessage";

const PAGE = 20;

export function DeliveriesTab({ mode }: { mode: Mode }) {
  const { t } = useI18n();
  const n = t.notifications.deliveries;
  const u = t.ui.notify;
  const real = mode === "real";
  const [status, setStatus] = useState<NotifyDeliveryStatus | "">("");
  const [offset, setOffset] = useState(0);
  const page = useQuery(notifyDeliveriesQuery({ status, limit: PAGE, offset }, real));
  const filters = (
    <FilterBar
      className="in-card"
      groups={[
        {
          key: "status",
          label: t.ui.states.statusLabel,
          value: status,
          options: [{ value: "", label: n.allStatuses }, ...NOTIFY_DELIVERY_STATUSES.map((s) => ({ value: s, label: n.statusLabel[s] }))],
          onChange: (v) => {
            setStatus(v as typeof status);
            setOffset(0);
          },
        },
      ]}
    />
  );
  if (!real) return <Card title={u.sent} aside={<span>{u.sentAside}</span>}><List items={MOCK_NOTIFY_DELIVERIES} /></Card>;
  return (
    <Card title={u.sent} aside={<span>{u.sentAside}</span>}>
      {filters}
      <QueryBlock query={page} isEmpty={(d) => d.items.length === 0} empty={n.empty} onClearFilters={status ? () => { setStatus(""); setOffset(0); } : undefined}>
        {(d) => (
          <>
            <List items={d.items} withMessage />
            {d.total > PAGE && (
              <div className="row" style={{ padding: "10px 16px 14px" }}>
                <Btn small onClick={() => setOffset(Math.max(0, offset - PAGE))} disabled={offset === 0}>{u.prev}</Btn>
                <span className="xs mut2">{fill(u.pageOf, { from: offset + 1, to: Math.min(d.total, offset + PAGE), total: d.total })}</span>
                <Btn small onClick={() => setOffset(offset + PAGE)} disabled={offset + PAGE >= d.total}>{u.next}</Btn>
              </div>
            )}
          </>
        )}
      </QueryBlock>
    </Card>
  );
}

function List({ items, withMessage = false }: { items: NotifyDelivery[]; withMessage?: boolean }) {
  const { t } = useI18n();
  const titleOf = useDeliveryTitle();
  const n = t.notifications;
  const u = t.ui.notify;
  const now = useNow(60_000);
  return (
    <>
      {items.map((d) => {
        const bad = d.status === "failed" || d.status === "abandoned" || d.status === "no-receiver";
        const title = d.receiverName ? `${titleOf(d)} → ${d.receiverName}` : titleOf(d);
        const parts = [shortDateTime(d.createdAt, now), `${deliveryKindText(d, n.kind, u.kindNth)} · ${n.deliveries.statusLabel[d.status]}`];
        if (d.attempts > 1) parts.push(fill(u.attempts, { n: d.attempts }));
        if (d.errorKind) parts.push(u.errorKinds[d.errorKind]);
        return (
          <div className={`inc${bad ? "" : " done"}`} key={d.id}>
            <Dot tone={bad ? "warn" : ""} />
            <b>{d.incidentId ? <UiLink href={paths.incident(d.incidentId)}>{title}</UiLink> : title}</b>
            <span>
              {parts.join(" · ")}
              {d.lastError && hasRawReason(d.errorKind) && (
                <details className="xs mut2">
                  <summary>{u.showError}</summary>
                  <code>{d.lastError}</code>
                </details>
              )}
              {withMessage && d.receiverId !== 0 && <DeliveryMessage id={d.id} />}
            </span>
          </div>
        );
      })}
    </>
  );
}
