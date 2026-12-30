"use client";

/**
 * 服务清单页的「接入体检」视图（/services/conformance）：全部服务各报了什么、缺什么（缺项多的在前，顺序由后端定），
 * 上面一张表是各检查项缺了 / 只有旧名的服务数（后端数好）。点服务进它的详情看体检卡。这一页看的是应用报得对不对，集群本身缺什么在环境体检。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { useQuery } from "@tanstack/react-query";
import type { ConformanceListView } from "@/api/conformance";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { conformanceListQuery } from "@/queries/conformance";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Card, Empty, Kv, PageHeader } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { ServicesViewSwitch } from "@/ui/services/ServicesViewSwitch";
import { namespaceText } from "@/ui/services/outside";

export default function ServiceConformancePage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = t.ui.conformance;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: c.list.title }]);
  const { clusterId } = useCurrentCluster();
  const query = useQuery(conformanceListQuery(clusterId));
  const v = query.data;
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={c.list.desc} actions={<><Btn small href={paths.environment()}>{t.ui.environment.title}</Btn><ServicesViewSwitch current="conformance" /></>} />
      {v && v.status !== "ok" ? (
        <Card className="c12" title={c.list.title}>
          <Empty>{fill(c.status[v.status] ?? v.status, { minutes: v.limits.intervalMinutes })}</Empty>
        </Card>
      ) : (
        <>
          <Card title={c.list.keysTitle} className="c12" pad aside={v?.checkedAt ? <span>{fill(c.checked, { time: shortDateTime(v.checkedAt, new Date()), minutes: v.window.minutes })}</span> : null}>
            <QueryBlock query={query} requireCluster isEmpty={(d) => d.keys.length === 0} empty={c.list.none}>
              {(d) => <KeyCounts view={d} />}
            </QueryBlock>
          </Card>
          <Card title={c.list.tableTitle} className="c12">
            <QueryBlock query={query} requireCluster isEmpty={(d) => d.rows.length === 0} empty={c.list.empty}>
              {(d) => <ConformanceTable view={d} />}
            </QueryBlock>
          </Card>
        </>
      )}
    </main>
  );
}

function KeyCounts({ view }: { view: ConformanceListView }) {
  const { t } = useI18n();
  const c = t.ui.conformance;
  return <Kv rows={view.keys.map((k) => [c.keys[k.key] ?? k.key, fill(c.list.keyCount, { missing: k.missing, legacy: k.legacy })])} />;
}

function ConformanceTable({ view }: { view: ConformanceListView }) {
  const { t } = useI18n();
  const c = t.ui.conformance;
  const cols = c.list.cols;
  const keyLabel = (k: keyof typeof c.keys) => c.keys[k] ?? k;
  const rows = view.rows.map((r) => ({
    key: `${r.namespace}/${r.name}@${r.environment}`,
    href: `${paths.service(r.namespace, r.name, undefined, r.environment)}#conformance`,
    cells: {
      service: (
        <span className="stack">
          <ServiceName name={r.name} namespace={r.namespace} environment={r.environment} />
          <small className="mut2">{namespaceText(r.namespace, t.ui.services)}</small>
        </span>
      ),
      env: r.environment ? <Tag line>{r.environment}</Tag> : <span className="mut2">{t.ui.services.env.unlabeled}</span>,
      summary: <span>{fill(c.summary, { present: r.summary.present, legacy: r.summary.legacy, missing: r.summary.missing, na: r.summary.notApplicable })}</span>,
      missing: r.missing.length > 0 ? <span>{r.missing.map(keyLabel).join(c.sep)}</span> : <span className="mut2">{c.list.none}</span>,
      legacy: r.legacy.length > 0 ? <span>{r.legacy.map(keyLabel).join(c.sep)}</span> : <span className="mut2">{c.list.none}</span>,
      unrecognized: <span className="num">{r.unrecognized}</span>,
    },
  }));
  return (
    <Table
      label={c.list.tableTitle}
      columns={[
        { key: "service", header: cols.service, width: "minmax(160px,1.2fr)" },
        { key: "env", header: cols.env, width: "minmax(80px,0.5fr)" },
        { key: "summary", header: cols.summary, width: "minmax(200px,1.2fr)", wrap: true },
        { key: "missing", header: cols.missing, width: "minmax(160px,1.4fr)", wrap: true },
        { key: "legacy", header: cols.legacy, width: "minmax(120px,1fr)", wrap: true },
        { key: "unrecognized", header: cols.unrecognized, width: "96px", align: "right" },
      ]}
      rows={rows}
    />
  );
}
