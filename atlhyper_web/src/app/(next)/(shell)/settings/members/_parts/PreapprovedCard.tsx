"use client";

/** 预先批准的邮箱：在里面的人第一次用外部账号登录就进来，用过就去掉 */
import type { Admissions } from "@/queries/admissions";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { ago } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";

export function PreapprovedCard({ emails, real, onAdd, onRemove }: { emails: Admissions["preapproved"]; real: boolean; onAdd: () => void; onRemove: (email: string) => void }) {
  const { t } = useI18n();
  const p = t.ui.members.preapproved;
  const names = t.ui.levels.names as Record<number, string>;
  const now = useNow(60_000);
  return (
    <Card title={p.title} aside={real ? <Btn small icon="plus" onClick={onAdd}>{p.add}</Btn> : <LockedAction need="user.manage">{p.add}</LockedAction>}>
      <CardBody><p className="sm mut">{p.intro}</p>{emails.length === 0 && <p className="sm mut">{p.none}</p>}</CardBody>
      {emails.length > 0 && (
        <ul className="arrivals" aria-label={p.title}>
          {emails.map((e) => (
            <li key={e.email}>
              <span className="two"><b>{e.email}</b></span>
              <span><span className="chip">{`${e.role} · ${names[e.role]}`}</span></span>
              <span className="two"><small>{fill(p.addedBy, { who: e.addedBy, time: ago(e.addedAt, now, t.ui.time.ago) })}</small></span>
              <span className="row wrap ops">{real ? <Btn small onClick={() => onRemove(e.email)}>{p.remove}</Btn> : <LockedAction need="user.manage">{p.remove}</LockedAction>}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
