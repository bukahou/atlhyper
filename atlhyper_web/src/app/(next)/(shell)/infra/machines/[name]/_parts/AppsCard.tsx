"use client";

/** 这台机器上的应用：跑着哪些服务（点得进去），往哪里送、怎么写，超过上限没有存下来的有多少 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachineDetail } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import type { Translations } from "@/types/i18n";
import { fill } from "@/ui/format/template";
import { grouped, msText, percentText, rpsText } from "@/ui/format/number";
import { ago } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { composeExample, dockerRunExample, firewallCommand, plainExample } from "@/ui/machines/app-address";
import { NotCollected } from "@/ui/machines/ChangeCollect";
import { paths } from "@/ui/paths";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Tag } from "@/ui/primitives/basic";
import { Card, CardBody, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { namespaceText } from "@/ui/services/outside";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 现在为什么没有在收：没有选要收、正在换、要再跑一次命令、开口没有开起来 */
export function notReceivingText(m: MachineDetail["machine"], t: Translations): string {
  const s = t.ui.machines.apps;
  if (!m.collect.apps) return s.off;
  return m.switching ? s.switching : m.outdated ? s.rerun : s.notListening;
}

export function AppsCard({ query }: { query: UseQueryResult<MachineDetail> }) {
  const { t } = useI18n();
  const s = t.ui.machines.apps;
  const n = query.data?.apps.services.length ?? 0;
  return (
    <Card id="apps" title={s.title} className="c12" aside={n > 0 ? <span>{fill(s.count, { n })}</span> : undefined}>
      <QueryBlock query={query}>
        {({ machine: m, apps }) => (
          <>
            {apps.services.length > 0 && <Services list={apps.services} />}
            <CardBody>
              {apps.drops.map((d) => (
                <Note key={d.kind} tone="warn">{fill(s.dropped[d.kind], { n: grouped(d.items), size: formatBytes(d.bytes, 1), limit: formatBytes(d.bytesPerMinute, 0) })}</Note>
              ))}
              {!m.collect.apps ? (
                <NotCollected machine={m}>{notReceivingText(m, t)}</NotCollected>
              ) : !apps.receiver ? (
                <p className="sm mut">{notReceivingText(m, t)}</p>
              ) : (
                <>
                  {apps.services.length === 0 && <p className="sm mut">{s.empty}</p>}
                  <HowTo receiver={apps.receiver} open={apps.services.length === 0} perMinute={apps.spansPerMinute} />
                </>
              )}
            </CardBody>
          </>
        )}
      </QueryBlock>
    </Card>
  );
}

function Services({ list }: { list: MachineDetail["apps"]["services"] }) {
  const { t } = useI18n();
  const s = t.ui.machines.apps;
  const u = t.ui.services;
  const none = t.ui.machines.noReading;
  const now = useNow();
  return (
    <Table
      label={s.title}
      columns={[
        { key: "service", header: u.cols.service, width: "minmax(150px,1.6fr)", wrap: true },
        { key: "rps", header: u.cols.rps, width: "minmax(76px,auto)", align: "right" },
        { key: "error", header: u.cols.error, width: "minmax(64px,auto)", align: "right" },
        { key: "p95", header: u.cols.p95, width: "minmax(72px,auto)", align: "right" },
        { key: "last", header: s.last, width: "minmax(90px,auto)", align: "right" },
      ]}
      rows={list.map((x) => ({
        key: `${x.namespace}/${x.name}/${x.environment}`,
        href: paths.service(x.namespace, x.name, undefined, x.traced ? x.environment : undefined),
        cells: {
          service: (
            <span className="row wrap">
              <b className="mono brk">{x.name}</b>
              <small className="mut2">{namespaceText(x.namespace, u)}</small>
              {x.environment !== "" && <Tag line>{x.environment}</Tag>}
              {x.alsoOn.length > 0 && <small className="mut2 brk">{fill(s.alsoOn, { machines: x.alsoOn.join(t.ui.join.list) })}</small>}
            </span>
          ),
          rps: <span className="num">{x.traced ? rpsText(x.rps, u.units.perSec) : none}</span>,
          error: <span className="num">{x.traced ? `${percentText(x.errorPct)}%` : none}</span>,
          p95: <span className="num">{x.traced ? msText(x.p95Ms, u.units) : none}</span>,
          last: <span className="mut2">{ago(x.lastSeenAt, now, t.ui.time.ago)}</span>,
        },
      }))}
    />
  );
}

function HowTo({ receiver: r, open, perMinute }: { receiver: NonNullable<MachineDetail["apps"]["receiver"]>; open: boolean; perMinute: number }) {
  const { t } = useI18n();
  const s = t.ui.machines.apps.how;
  const failed = t.ui.machines.install.copyFailed;
  return (
    <details className="ed-more" open={open}>
      <summary>{s.title}</summary>
      <div className="stack">
        <p className="sm mut">{s.any}</p>
        <p className="sm">{s.plain}</p>
        <CopyLine text={plainExample(r)} failed={failed} />
        {r.dockerAddress !== "" ? (
          <>
            <p className="sm">{s.dockerRun}</p>
            <CopyLine text={dockerRunExample(r)} failed={failed} />
            <p className="sm">{s.compose}</p>
            <CopyLine text={composeExample(r)} failed={failed} />
            <p className="sm mut">{fill(s.firewall, { address: r.dockerAddress })}</p>
            <CopyLine text={firewallCommand(r)} failed={failed} />
          </>
        ) : (
          <p className="sm mut">{s.noDocker}</p>
        )}
        <p className="sm mut">{fill(s.grpc, { port: r.grpcPort })}</p>
        <p className="sm mut">{fill(s.limit, { n: grouped(perMinute) })}</p>
      </div>
    </details>
  );
}
