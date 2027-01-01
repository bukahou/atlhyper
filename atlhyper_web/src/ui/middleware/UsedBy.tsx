"use client";

/** 一行里写谁在用：用得多的几个写名字（先后由后端给），其余写还有几个 */
import type { MiddlewareUser } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { ServiceName } from "@/ui/identity/ServiceName";

const NAMED = 2;

export function UsedBy({ users }: { users: MiddlewareUser[] }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  if (users.length === 0) return <span className="mut2">{s.noUsers}</span>;
  return (
    <span className="mw-users">
      {users.slice(0, NAMED).map((u) => <ServiceName key={`${u.namespace}/${u.service}/${u.environment}`} name={u.service} namespace={u.namespace || undefined} environment={u.environment} small />)}
      {users.length > NAMED && <small className="mut2">{fill(s.moreUsers, { n: users.length - NAMED })}</small>}
    </span>
  );
}
