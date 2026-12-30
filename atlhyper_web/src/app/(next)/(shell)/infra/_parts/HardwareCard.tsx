"use client";

/**
 * 硬件健康（集群的节点，加上不在集群里的机器）：都正常时只占一行；有要注意的项时列出来（判定与排序在后端），最后一行是其余都正常的项数。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { hardwareHealthQuery } from "@/queries/observe-metrics";
import { fill } from "@/ui/format/template";
import { hardwarePart, hardwareSymptom } from "@/ui/infra/hardware-text";
import { Dot, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function HardwareCard() {
  const { t } = useI18n();
  const s = t.ui.infra.hardware;
  const { clusterId } = useCurrentCluster();
  const query = useQuery(hardwareHealthQuery(clusterId));
  const d = query.data;
  const checks = d ? d.checks + d.machines.checks : 0;
  const issues = d ? [...d.issues, ...d.machines.issues] : [];
  const aside = d ? fill(s.aside, { checks, count: issues.length }) : "";
  if (checks > 0 && issues.length === 0) {
    return (
      <Card className="c12">
        <div className="card-ln">
          <span>
            <Dot tone="ok" /> {fill(s.allGood, { checks })}
          </span>
        </div>
      </Card>
    );
  }
  return (
    <Card title={s.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={() => checks === 0} empty={s.empty}>
        {() => (
          <Table
            label={s.title}
            columns={[
              { key: "node", header: s.cols.node, width: "130px" },
              { key: "part", header: s.cols.part, width: "120px" },
              { key: "symptom", header: s.cols.symptom, width: "minmax(220px,2fr)", wrap: true },
              { key: "status", header: s.cols.status, width: "64px", align: "right" },
            ]}
            rows={[
              ...issues.map((is, i) => ({
                key: `${is.nodeName}-${is.part}-${i}`,
                cells: {
                  node: <span className="mono">{is.nodeName}</span>,
                  part: hardwarePart(is, s),
                  symptom: hardwareSymptom(is, s),
                  status: <Tag tone={is.status === "crit" ? "crit" : "warn"}>{is.status === "crit" ? s.crit : s.warn}</Tag>,
                },
              })),
              {
                key: "rest",
                cells: {
                  node: <span className="mono">{s.rest}</span>,
                  part: fill(s.restCount, { count: checks - issues.length }),
                  symptom: s.restSymptom,
                  status: <Tag>{s.ok}</Tag>,
                },
              },
            ]}
          />
        )}
      </QueryBlock>
    </Card>
  );
}
