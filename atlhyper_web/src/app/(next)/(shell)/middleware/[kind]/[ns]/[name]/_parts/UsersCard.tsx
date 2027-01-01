"use client";

/** 哪几个服务在用它、用多少（调用方记的，用得多的在前）；点一行进那个服务。没有人用、没有报过收成一行 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { msText, percentText, rpsText } from "@/lib/format/number";
import { ServiceName } from "@/ui/identity/ServiceName";
import { paths } from "@/lib/paths";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Table } from "@/ui/primitives/table";
import { NeedText } from "@/ui/states/Locked";
import { StaleMark } from "@/ui/states/Stale";

const FIRST = 12;

export function UsersCard({ system: x, addressHidden }: { system: MiddlewareSystem; addressHidden: boolean }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const u = s.users;
  const units = t.ui.services.units;
  const { shown, more } = useFirstRows(x.users, FIRST);
  if (x.users.length === 0) return <Card className="c12"><PlainLine title={u.title}>{x.usersKnown ? u.none : u.unknown}</PlainLine></Card>;
  const databases = x.users.some((r) => r.databases.length > 0);
  const addresses = x.users.some((r) => r.addresses.length > 0);
  return (
    <Card title={u.title} aside={<span>{u.aside}</span>} className="c12">
      <StaleMark signal="traces">
        <Table
          label={u.title}
          columns={[
            { key: "service", header: u.cols.service, width: "minmax(190px,1.4fr)" },
            { key: "rate", header: u.cols.rate, width: "minmax(90px,.6fr)", align: "right" as const },
            { key: "avg", header: u.cols.avg, width: "minmax(80px,.6fr)", align: "right" as const },
            { key: "p95", header: u.cols.p95, width: "minmax(80px,.6fr)", align: "right" as const },
            { key: "failed", header: u.cols.failed, width: "minmax(70px,.5fr)", align: "right" as const },
            ...(databases ? [{ key: "databases", header: u.cols.databases, width: "minmax(100px,1fr)", wrap: true }] : []),
            ...(addresses ? [{ key: "addresses", header: u.cols.addresses, width: "minmax(180px,1.6fr)", wrap: true }] : []),
          ]}
          rows={shown.map((r) => ({
            key: `${r.namespace}/${r.service}/${r.environment}`,
            href: r.namespace ? paths.service(r.namespace, r.service, undefined, r.environment) : undefined,
            cells: {
              service: <ServiceName name={r.service} namespace={r.namespace || undefined} environment={r.environment} withEnv />,
              rate: <span className="num">{rpsText(r.perSecond, units.perSec)}</span>,
              avg: <span className="num">{msText(r.avgMs, units)}</span>,
              p95: <span className="num">{msText(r.p95Ms, units)}</span>,
              failed: <span className={r.errorPct > 0 ? "num t-crit" : "num"}>{percentText(r.errorPct)}%</span>,
              databases: r.databases.length > 0 ? <span className="mono brk">{r.databases.join(t.ui.join.list)}</span> : null,
              addresses: r.addresses.length > 0 ? <span className="mono brk">{r.addresses.join(t.ui.join.list)}</span> : null,
            },
          }))}
        />
      </StaleMark>
      {more}
      {addressHidden && !x.tracesOnly && <p className="card-bd sm mut2"><NeedText need="traces.read" text={s.traces.addressHidden} /></p>}
    </Card>
  );
}
