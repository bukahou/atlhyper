"use client";

/**
 * 服务清单页的「接入体检」视图（/services/conformance）：有缺的服务一个一行，直接写缺什么；都报齐了的收成一行。
 * 谁有缺、先后、各检查项几个服务缺，都由后端定；点上面一样只看缺它的。点服务进它的详情看每一项。
 * 这一页看的是应用报得对不对，集群本身缺什么在环境体检。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ConformanceListView, ConformanceRow } from "@/api/conformance";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { conformanceListQuery } from "@/queries/conformance";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { ServiceName } from "@/ui/identity/ServiceName";
import { Btn, Chip } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Hint } from "@/ui/primitives/Hint";
import { Card, Empty } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/lib/paths";
import { ServicesViewSwitch } from "@/ui/services/ServicesViewSwitch";

export default function ServiceConformancePage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = t.ui.conformance;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: c.list.title }]);
  const { clusterId } = useCurrentCluster();
  const query = useQuery(conformanceListQuery(clusterId));
  const v = query.data;
  const judged = v?.status === "ok" && v.rows.length + v.complete.length > 0;
  return (
    <main className="content">
      <div className="c12 log-head svc-head">
        <h1>{s.title}</h1>
        <ServicesViewSwitch current="conformance" />
        <Btn small href={paths.environment()}>{t.ui.environment.title}</Btn>
        {v?.checkedAt && <small>{fill(c.checked, { time: shortDateTime(v.checkedAt, new Date()), minutes: v.window.minutes })}</small>}
        <Hint>{c.list.desc}</Hint>
      </div>
      {judged ? (
        <>
          {v.rows.length > 0 && <GapsCard view={v} />}
          {v.complete.length > 0 && (
            <FoldCard id="complete" title={fill(c.list.complete, { n: v.complete.length })}>
              <ConformanceTable rows={v.complete} />
            </FoldCard>
          )}
        </>
      ) : (
        <Card className="c12" title={c.list.title}>
          <QueryBlock query={query} requireCluster>
            {(d) => <Empty>{d.status === "ok" ? c.list.empty : fill(c.status[d.status] ?? d.status, { minutes: d.limits.intervalMinutes })}</Empty>}
          </QueryBlock>
        </Card>
      )}
    </main>
  );
}

type Key = ConformanceListView["keys"][number]["key"];

/** 有缺的服务。上面各检查项写着几个服务缺、几个只有旧名，点一样只看这几个 */
function GapsCard({ view }: { view: ConformanceListView }) {
  const { t } = useI18n();
  const c = t.ui.conformance;
  const [picked, setPicked] = useState<Key | "">("");
  const rows = picked ? view.rows.filter((r) => r.missing.includes(picked) || r.legacy.includes(picked)) : view.rows;
  return (
    <Card title={fill(c.list.gaps, { n: view.rows.length })} className="c12">
      <div className="chips conf-keys">
        <Chip on={picked === ""} onClick={() => setPicked("")}>{c.list.all}</Chip>
        {view.keys.map((k) => (
          <Chip key={k.key} on={picked === k.key} onClick={() => setPicked(k.key)}>
            {c.keys[k.key] ?? k.key}
            {k.missing > 0 && <small>{fill(c.list.keyMissing, { n: k.missing })}</small>}
            {k.legacy > 0 && <small>{fill(c.list.keyLegacy, { n: k.legacy })}</small>}
          </Chip>
        ))}
      </div>
      <ConformanceTable rows={rows} />
    </Card>
  );
}

function ConformanceTable({ rows }: { rows: ConformanceRow[] }) {
  const { t } = useI18n();
  const c = t.ui.conformance;
  const { cols } = c.list;
  const names = (keys: Key[]) => keys.map((k) => c.keys[k] ?? k).join(c.sep);
  const withGaps = rows.some((r) => r.missing.length + r.legacy.length > 0);
  return (
    <div className={withGaps ? "conf-list" : "conf-list no-gaps"}>
      <Table
        ownPhone
        label={withGaps ? cols.missing : cols.service}
        columns={[
          { key: "service", header: cols.service, width: "minmax(200px,1.3fr)" },
          ...(withGaps ? [{ key: "gaps", header: cols.missing, width: "minmax(280px,2.6fr)", wrap: true }] : []),
          { key: "had", header: cols.had, width: "minmax(170px,.7fr)" },
          { key: "unrecognized", header: cols.unrecognized, width: "minmax(110px,.4fr)", align: "right" as const },
        ]}
        rows={rows.map((r) => ({
          key: `${r.namespace}/${r.name}@${r.environment}`,
          href: `${paths.service(r.namespace, r.name, undefined, r.environment)}#conformance`,
          cells: {
            service: <ServiceName name={r.name} namespace={r.namespace} environment={r.environment} withEnv />,
            gaps: (
              <span className="stack">
                {r.missing.length > 0 && <span>{fill(c.list.missing, { names: names(r.missing) })}</span>}
                {r.legacy.length > 0 && <small className="mut2">{fill(c.list.legacy, { names: names(r.legacy) })}</small>}
              </span>
            ),
            had: <span className="mut2">{fill(c.list.had, { present: r.summary.present, na: r.summary.notApplicable })}</span>,
            unrecognized: r.unrecognized > 0 ? <span className="mut2">{fill(c.list.unrecognized, { n: r.unrecognized })}</span> : null,
          },
        }))}
      />
    </div>
  );
}
