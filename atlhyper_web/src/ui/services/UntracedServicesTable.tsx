"use client";

/**
 * 没有链路数据的服务：名字、命名空间、Pod。顺序就是后端给的（按命名空间、名字）；点一行进服务详情。
 */
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

export function UntracedServicesTable({ rows }: { rows: ServiceRow[] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  return (
    <Table
      label={s.untraced.title}
      columns={[
        { key: "name", header: s.cols.service, width: "minmax(150px,1.2fr)" },
        { key: "namespace", header: s.cols.namespace, width: "minmax(96px,1fr)" },
        { key: "pods", header: s.cols.pods, width: "56px", align: "right" },
      ]}
      rows={rows.map((r) => ({
        key: `${r.namespace}/${r.name}`,
        href: paths.service(r.namespace, r.name),
        cells: {
          name: <b>{r.name}</b>,
          namespace: <span className="mut2">{r.namespace}</span>,
          pods: <span className="num">{r.pods ? `${r.pods.ready} / ${r.pods.total}` : "—"}</span>,
        },
      }))}
    />
  );
}
