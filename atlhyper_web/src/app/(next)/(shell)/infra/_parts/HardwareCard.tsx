"use client";

/**
 * 硬件健康：都正常时只占一行；有要注意的项时列出来（判定与排序在后端），最后一行是其余都正常的项数。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { hardwareHealthQuery } from "@/queries/observe-metrics";
import { fill } from "@/ui/format/template";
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
  const aside = d ? fill(s.aside, { checks: d.checks, count: d.issues.length }) : "";
  if (d && d.checks > 0 && d.issues.length === 0) {
    return (
      <Card className="c12">
        <div className="card-ln">
          <span>
            <Dot tone="ok" /> {fill(s.allGood, { checks: d.checks })}
          </span>
        </div>
      </Card>
    );
  }
  return (
    <Card title={s.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(h) => h.checks === 0} empty={s.empty}>
        {(h) => (
          <Table
            label={s.title}
            columns={[
              { key: "node", header: s.cols.node, width: "100px" },
              { key: "part", header: s.cols.part, width: "120px" },
              { key: "symptom", header: s.cols.symptom, width: "minmax(220px,2fr)", wrap: true },
              { key: "status", header: s.cols.status, width: "64px", align: "right" },
            ]}
            rows={[
              ...h.issues.map((is, i) => {
                const symptomKey = is.part === "fan" && is.value !== null ? "fan_rpm" : is.part;
                return {
                  key: `${is.nodeName}-${is.part}-${i}`,
                  cells: {
                    node: <span className="mono">{is.nodeName}</span>,
                    part: s.parts[is.part] ?? is.part,
                    symptom: fill(s.symptoms[symptomKey] ?? "", { value: is.value ?? "", device: is.device ? fill(s.device, { device: is.device }) : "" }) + (is.aboveOthers === null ? "" : fill(s.aboveOthers, { n: is.aboveOthers })),
                    status: <Tag tone={is.status === "crit" ? "crit" : "warn"}>{is.status === "crit" ? s.crit : s.warn}</Tag>,
                  },
                };
              }),
              {
                key: "rest",
                cells: {
                  node: <span className="mono">{s.rest}</span>,
                  part: fill(s.restCount, { count: h.checks - h.issues.length }),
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
