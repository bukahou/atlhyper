"use client";

/**
 * 没有链路数据的服务：名字、命名空间、Pod。顺序就是后端给的（按命名空间、名字）；点一行进服务详情。
 * 背后是同一个工作负载的几个 Service 后端已并成一行，其余的名字写在名字下面。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/lib/paths";

export function UntracedServicesTable({ rows }: { rows: ServiceRow[] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  return (
    <Table
      label={s.untraced.title}
      columns={[
        { key: "name", header: s.cols.service, width: "minmax(150px,1.2fr)", wrap: true },
        { key: "namespace", header: s.cols.namespace, width: "minmax(96px,1fr)" },
        { key: "pods", header: s.cols.pods, width: "56px", align: "right" },
      ]}
      rows={rows.map((r) => ({
        key: `${r.namespace}/${r.name}`,
        href: paths.service(r.namespace, r.name),
        cells: {
          name: (
            <span className="stack">
              <ServiceName name={r.name} namespace={r.namespace} />
              {r.alsoServices.length > 0 && <small className="mut2">{fill(s.untraced.also, { names: r.alsoServices.join(t.ui.join.list) })}</small>}
            </span>
          ),
          namespace: <span className="mut2">{r.namespace}</span>,
          pods: <span className="num">{r.pods ? `${r.pods.ready} / ${r.pods.total}` : "—"}</span>,
        },
      }))}
    />
  );
}
