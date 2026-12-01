"use client";

/**
 * 故障链卡片：事件成员一环一行（服务 → Pod → 节点），共用时间轴。曲线、起点、比源头晚多久、取不到曲线的原因都由后端给。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { ChainChart } from "@/ui/charts/ChainChart";
import { fill } from "@/ui/format/template";
import { delayLabel } from "@/ui/incidents/format";
import { useChainLanes } from "@/ui/incidents/useChainLanes";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function IncidentChainCard({ id }: { id: string }) {
  const { t } = useI18n();
  const c = t.ui.incidents.chain;
  const query = useQuery(incidentChainQuery(id));
  const lanes = useChainLanes();
  const aside = query.data?.propagationSeconds != null ? fill(c.propagation, { d: delayLabel(query.data.propagationSeconds, c.delay) }) : c.sub;
  return (
    <Card title={c.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock query={query} isEmpty={(x) => x.lanes.length === 0} empty={c.empty}>
        {(x) => (
          <>
            <ChainChart lanes={lanes(x)} times={x.timestamps} label={c.title} />
            <div className="chain-ft">
              <span className="legend">
                <span><i className="crit" />{c.legend.onset}</span>
                <span><i className="dash" />{c.legend.prop}</span>
                <span>▼ {c.legend.mark}</span>
              </span>
            </div>
          </>
        )}
      </QueryBlock>
    </Card>
  );
}
