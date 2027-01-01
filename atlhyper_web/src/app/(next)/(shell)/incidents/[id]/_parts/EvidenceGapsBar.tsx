"use client";

/**
 * 这一项证据不足：还没关闭的事件这一轮所依据的某一路采集断了时，顶上多一行「哪一路、沿用还是没采到、最后可信时间」，
 * 后面一句说采集恢复前事件停在当前状态。哪一路、什么状态由后端给码（evidenceGaps），这里按码取文案；没有缺口时不显示。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { Icon } from "@/ui/primitives/icons";

export function EvidenceGapsBar({ detail, now }: { detail: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const g = t.aiops.detail.evidenceGaps;
  const gaps = detail.evidenceGaps;
  if (!gaps?.length) return null;
  return (
    <div className="owner-bar c12">
      <Icon name="clock" />
      <span className="grow">
        {gaps.map((gap) => {
          const vars = { source: g.sources[gap.source] ?? gap.source, state: g.states[gap.state] ?? gap.state };
          return (
            <span key={gap.source} style={{ display: "block" }}>
              {gap.lastSuccessAt ? fill(gap.source === "node_readings" ? g.nodeReadings : g.line, { ...vars, time: shortDateTime(gap.lastSuccessAt, now) }) : fill(g.lineNoTime, vars)}
            </span>
          );
        })}
        <small className="mut2" style={{ display: "block" }}>{g.note}</small>
      </span>
    </div>
  );
}
