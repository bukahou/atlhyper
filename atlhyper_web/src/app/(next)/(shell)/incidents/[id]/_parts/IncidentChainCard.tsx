"use client";

/**
 * 故障链卡片：事件成员一环一行（服务 → Pod → 节点），共用时间轴；点一行，下面换成这一环的证据（默认是源头）。
 * 曲线、起点、比源头晚多久、取不到曲线的原因、证据与判断都由后端给。复发过的事件时间轴是这一轮，图下写出这一轮的各段起止。
 */
import { useState } from "react";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { ChainChart } from "@/ui/charts/ChainChart";
import { fill } from "@/ui/format/template";
import { EvidencePanel } from "@/ui/incidents/EvidencePanel";
import { delayLabel } from "@/ui/incidents/format";
import { roundAxisText } from "@/lib/incident/round";
import { useChainLanes } from "@/ui/incidents/useChainLanes";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { EVIDENCE_ANCHOR } from "./IncidentEvidenceCard";

export function IncidentChainCard({ id }: { id: string }) {
  const { t } = useI18n();
  const c = t.ui.incidents.chain;
  const query = useQuery(incidentChainQuery(id));
  const lanes = useChainLanes();
  // 从总览、调查回答点某一环进来时，地址里带着那一环
  const [picked, setPicked] = useState<string | null>(useSearchParams().get("lane"));
  const aside = query.data?.propagationSeconds != null ? fill(c.propagation, { d: delayLabel(query.data.propagationSeconds, c.delay) }) : c.sub;
  return (
    <Card title={c.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock
        query={query}
        isEmpty={(x) => x.lanes.length === 0}
        empty={
          // 成员都是画不成曲线的种类（后端判）：指到下面的关键证据
          query.data?.emptyReason === "no_drawable_members" ? (
            <>
              {c.emptyNoDrawable} <a href={`#${EVIDENCE_ANCHOR}`}>{c.toEvidence}</a>
            </>
          ) : (
            c.empty
          )
        }
      >
        {(x) => {
          // 没点过时选本事件的源头（组员页上是这一起的起点）；点过的那一环不在了（链变了）也回到它
          const rootIndex = Math.max(0, x.lanes.findIndex((l) => l.role === "root" || l.role === "local_root"));
          const index = picked === null ? rootIndex : Math.max(0, x.lanes.findIndex((l) => l.entity.key === picked));
          const lane = x.lanes[index];
          return (
            <>
              <ChainChart lanes={lanes(x)} times={x.timestamps} label={c.title} selected={index} onSelect={(k) => x.lanes[k].type !== "more" && setPicked(x.lanes[k].entity.key)} />
              {x.round && <p className="sm mut">{roundAxisText(x.round, c)}</p>}
              <div className="chain-ft">
                <span className="legend">
                  <span><i className="crit" />{c.legend.onset}</span>
                  <span><i className="dash" />{c.legend.prop}</span>
                  <span>▼ {c.legend.mark}</span>
                </span>
                <span>{c.pickHint}</span>
              </div>
              <EvidencePanel incidentId={id} lane={lane.entity.key} name={lane.entity.name} kind={lane.entity.kind} namespace={lane.entity.namespace} present={lane.entity.present !== false} window={x.window} />
            </>
          );
        }}
      </QueryBlock>
    </Card>
  );
}
