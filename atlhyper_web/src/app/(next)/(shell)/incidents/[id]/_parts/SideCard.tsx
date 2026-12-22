"use client";

/**
 * 侧卡：恢复没有、观察到什么时候；出问题的那条指标；影响、被连带、处理人、来源、盯着的错误、前后相接的几起、复盘写到哪。
 * 访客也看得到（条件的名字与阈值、处理人的名字由后端按权限裁）
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain, IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { sideStatus } from "@/lib/incident/page";
import { recoveryText } from "@/lib/incident/recovery";
import { observationText } from "@/lib/incident/round";
import { isActive, isPlanned } from "@/ui/incidents/format";
import { FocusChart } from "./FocusChart";
import { POSTMORTEM_ANCHOR } from "./PostmortemCard";
import { SideFacts } from "./SideFacts";

export function SideCard({ x, chain, now }: { x: IncidentDetail; chain: UseQueryResult<IncidentChain>; now: Date }) {
  const { t } = useI18n();
  const side = t.ui.incidentPage.side;
  const d = t.aiops.detail;
  const status = sideStatus(x, side);
  const live = isActive(x.state) && !x.clearing;
  const typeLabel = t.ui.incidents.subjectType[x.subjectType] ?? x.subjectType;
  // 计划内的不催复盘；进行中的还没有复盘状态
  const pm = isPlanned(x) ? undefined : side.pm[x.postmortemStatus ?? ""];
  return (
    <aside className="card ed-side if-side">
      <div className="if-stat">
        <h2 className={status.tone || undefined}>{status.text}</h2>
        {x.observation && <p>{observationText(x.observation, d, now)}</p>}
        {x.actualRecovery && <p>{recoveryText(x.actualRecovery, typeLabel, d, now)}</p>}
        {chain.data && <FocusChart chain={chain.data} live={live} />}
      </div>
      <SideFacts x={x} chain={chain.data} now={now} />
      {pm && (
        <a className="ed-inc" href={`#${POSTMORTEM_ANCHOR}`}>
          <span>
            {pm[0]}
            <small>{pm[1]}</small>
          </span>
          <span>{side.view}</span>
        </a>
      )}
    </aside>
  );
}
