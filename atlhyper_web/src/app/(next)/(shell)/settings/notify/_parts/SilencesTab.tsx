"use client";

import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { notifySilencesQuery } from "@/queries/notify";
import type { NotifySilence } from "@/types/notify";
import { MOCK_NOTIFY_SILENCES } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import type { Mode } from "./mode";

export function SilencesTab({ mode, onExpire }: { mode: Mode; onExpire: (s: NotifySilence) => void }) {
  const real = mode === "real";
  const active = useQuery(notifySilencesQuery("active", real));
  const pending = useQuery(notifySilencesQuery("pending", real));
  const expired = useQuery(notifySilencesQuery("expired", real));
  if (!real) {
    return <SilencesView live={MOCK_NOTIFY_SILENCES.filter((s) => s.state !== "expired")} ended={MOCK_NOTIFY_SILENCES.filter((s) => s.state === "expired")} real={false} onExpire={onExpire} />;
  }
  return (
    <QueryBlock query={active}>
      {(a) => (
        <QueryBlock query={expired}>
          {(e) => <SilencesView live={[...a, ...(pending.data ?? [])]} ended={e} real onExpire={onExpire} />}
        </QueryBlock>
      )}
    </QueryBlock>
  );
}

function SilencesView({ live, ended, real, onExpire }: { live: NotifySilence[]; ended: NotifySilence[]; real: boolean; onExpire: (s: NotifySilence) => void }) {
  const { t } = useI18n();
  const n = t.notifications.silences;
  const u = t.ui.notify;
  const now = useNow(30_000);
  const scope = (s: NotifySilence) => [s.clusterId || n.allClusters, s.namespace || n.allNamespaces, s.subject || n.allSubjects].join(" / ");
  const left = (s: NotifySilence) => {
    const ms = new Date(s.endsAt).getTime() - now.getTime();
    if (s.state === "pending") return n.stateLabel.pending;
    return fill(u.minutesLeft, { n: Math.max(0, Math.ceil(ms / 60_000)) });
  };
  return (
    <>
      <Card title={n.stateLabel.active}>
        {live.length === 0 ? (
          <div className="empty">{n.empty.active}</div>
        ) : (
          <Table
            stack
            label={n.stateLabel.active}
            columns={[
              { key: "scope", header: n.scope, width: "minmax(180px,1.4fr)", wrap: true },
              { key: "left", header: u.timeLeft, width: "90px" },
              { key: "comment", header: n.comment, width: "minmax(160px,1.5fr)", wrap: true },
              { key: "by", header: n.createdBy, width: "90px" },
              { key: "ops", header: "", width: "minmax(100px,auto)", align: "right" },
            ]}
            rows={live.map((s) => ({
              key: String(s.id),
              cells: {
                scope: <span className="mono">{scope(s)}</span>,
                left: <span className="num hot">{left(s)}</span>,
                comment: s.comment,
                by: s.createdBy,
                ops: real ? <Btn small onClick={() => onExpire(s)}>{n.expire}</Btn> : <LockedAction need="notify.manage">{n.expire}</LockedAction>,
              },
            }))}
          />
        )}
      </Card>
      <Card title={u.silenceEnded} aside={<span>{u.silenceEndedAside}</span>}>
        {ended.length === 0 ? (
          <div className="empty">{n.empty.expired}</div>
        ) : (
          <Table
            stack
            label={u.silenceEnded}
            columns={[
              { key: "scope", header: n.scope, width: "minmax(180px,1.4fr)", wrap: true },
              { key: "when", header: u.silenceWhen, width: "minmax(170px,1.3fr)" },
              { key: "comment", header: n.comment, width: "minmax(160px,1.5fr)", wrap: true },
              { key: "by", header: n.createdBy, width: "90px" },
            ]}
            rows={ended.map((s) => ({
              key: String(s.id),
              cells: {
                scope: <span className="mono">{scope(s)}</span>,
                when: <span className="mut2">{`${shortDateTime(s.startsAt, now)} → ${shortDateTime(s.endsAt, now)}`}</span>,
                comment: s.comment,
                by: s.createdBy,
              },
            }))}
          />
        )}
      </Card>
    </>
  );
}
