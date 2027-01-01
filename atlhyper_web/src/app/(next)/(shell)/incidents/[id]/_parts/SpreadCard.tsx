"use client";

/**
 * 「怎么传开的」：一处一行、同一条时间轴；线是那个服务自己的颜色，只有真的坏着的那一段是红的；标出发布、发现、通知的时刻。
 * 画的是坏掉的那个数；没有逐分钟的数的（副本断了、从外面打不开）只画一段，写成几句。起止、最高、平时、晚多久都由后端给。
 * 查过没问题的、没有单独检查过的各写一行。点一处，下面列它的证据
 */
import { ServiceTile } from "@/ui/identity/Tile";
import { useState } from "react";
import { useSearchParams } from "next/navigation";
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { roundAxisText } from "@/lib/incident/round";
import { marksOnAxis, rowLines, rowName, type SpreadRow } from "@/lib/incident/spread";
import { SpreadAxis, SpreadLane } from "@/ui/charts/SpreadLane";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { EvidencePanel } from "@/ui/incidents/EvidencePanel";
import { useSpreadIdentity } from "@/ui/incidents/useSpreadIdentity";
import { Dot } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

export const SPREAD_ANCHOR = "incident-spread";

interface Props {
  incidentId: string;
  /** 事件自己的集群 */
  clusterId: string;
  query: UseQueryResult<IncidentChain>;
  picked: string | null;
  onPick: (lane: string | null) => void;
}

/** 从总览、回答里点某一处进来时，地址里带着那一处的实体键 */
export function useNamedLane(): string | null {
  const [lane] = useState(useSearchParams().get("lane"));
  return lane;
}

export function SpreadCard({ incidentId, clusterId, query, picked, onPick }: Props) {
  const { t } = useI18n();
  const c = t.ui.glance.spread;
  const now = useNow(60_000);
  return (
    <Card id={SPREAD_ANCHOR} title={c.title} aside={<Hint>{c.hint}</Hint>} className="if-spread">
      <QueryBlock query={query} isEmpty={(x) => x.spread.rows.length === 0} empty={c.empty}>
        {(x) => {
          const { rows, more, checked, unchecked } = x.spread;
          const lane = x.lanes.find((l) => l.key === picked || l.entity.key === picked);
          const names = (list: { lane: string; name: string }[], template: string) => {
            const [before, after] = template.split("{names}");
            return (
              <div className="mut">
                {before}
                {list.map((n, i) => (
                  <span key={n.lane}>
                    {i > 0 && t.ui.join.list}
                    <button type="button" className="g-name" title={c.evidence} onClick={() => onPick(n.lane)}>{n.name}</button>
                  </span>
                ))}
                {after}
              </div>
            );
          };
          const early = x.spread.marks.find((m) => m.kind === "release" && m.at < x.window.from);
          return (
            <>
              {rows.map((r, i) => (
                <Row key={`${r.lane}-${i}`} row={r} chain={x} first={i === 0} now={now} on={!!lane && lane.key === r.lane} onPick={() => onPick(lane?.key === r.lane ? null : r.lane)} />
              ))}
              <SpreadAxis from={x.window.from} to={x.window.to} />
              {early && <div className="g-li"><Dot /><div className="mut">{fill(c.releaseBefore, { at: shortDateTime(early.at, now), name: early.name })}</div></div>}
              {more > 0 && <div className="g-li"><Dot /><div className="mut">{fill(c.more, { n: more })}</div></div>}
              {checked.length > 0 && <div className="g-li"><Dot tone="ok" />{names(checked, c.checked)}</div>}
              {unchecked.length > 0 && <div className="g-li"><Dot />{names(unchecked, c.unchecked)}</div>}
              {x.round && <p className="g-li mut2 sm">{roundAxisText(x.round, t.ui.incidents.chain)}</p>}
              {lane && lane.type !== "more" && (
                <EvidencePanel clusterId={clusterId} incidentId={incidentId} lane={lane.entity.key} name={lane.entity.host || rowName({ name: lane.entity.name, type: lane.entity.kind }, t.ui.incidents.subjectType)} kind={lane.entity.kind} namespace={lane.entity.namespace} present={lane.entity.present !== false} window={x.window} />
              )}
            </>
          );
        }}
      </QueryBlock>
    </Card>
  );
}

function Row({ row, chain, first, now, on, onPick }: { row: SpreadRow; chain: IncidentChain; first: boolean; now: Date; on: boolean; onPick: () => void }) {
  const { t } = useI18n();
  const c = t.ui.glance.spread;
  const name = rowName(row, t.ui.incidents.subjectType);
  const service = useSpreadIdentity()(row);
  const text = rowLines(row, now, { copy: c, metrics: t.ui.incidents.chain.metric, types: t.ui.incidents.subjectType, units: t.ui.services.units, delay: t.ui.incidents.chain.delay });
  const body = (
    <>
      <div className="g-who">
        <b title={name}>{service && <ServiceTile of={service} small />}{name}</b>
        <small>{[c[row.role], text.sub].filter(Boolean).join(" · ")}</small>
      </div>
      <SpreadLane row={row} times={chain.timestamps} window={chain.window} marks={first ? marksOnAxis(chain, c.marks) : []} label={`${name} ${text.sub} ${text.value}`} hue={service?.color} />
      <div className="val">
        <strong>{text.value}</strong>
        {text.note}
      </div>
    </>
  );
  if (!row.lane) return <div className="g-lane">{body}</div>;
  return (
    <button type="button" className={`g-lane${on ? " on" : ""}`} aria-expanded={on} title={c.evidence} onClick={onPick}>
      {body}
    </button>
  );
}
