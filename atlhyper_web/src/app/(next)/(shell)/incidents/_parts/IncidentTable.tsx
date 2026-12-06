"use client";

/**
 * 全部事件：主体名与类型、严重度、开始（复发过的另写复发几次与最近一次）、实际出问题的时长（后端给的各段相加）、峰值风险（百分制，后端给）、状态。点一行打开那起事件。
 */
import type { Incident } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { activeDurationText, durationLabel, isActive, SEVERITY_TONE, severityStrong } from "@/ui/incidents/format";
import { MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

/** 峰值风险的颜色按后端给的等级（⛔ 不在前端按分数分档） */
const RISK_TONE: Record<string, Tone> = { critical: "crit", high: "crit", medium: "warn" };

export function IncidentTable({ incidents }: { incidents: Incident[] }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const now = useNow(60_000);
  return (
    <Table
      label={s.table.title}
      columns={[
        { key: "incident", header: s.table.incident, width: "minmax(220px,2.2fr)" },
        { key: "severity", header: s.table.severity, width: "72px" },
        { key: "started", header: s.table.started, width: "150px" },
        { key: "duration", header: s.table.duration, width: "minmax(170px,1fr)" },
        { key: "risk", header: s.table.risk, width: "minmax(110px,1fr)" },
        { key: "owner", header: s.owner.column, width: "minmax(80px,0.8fr)" },
        { key: "postmortem", header: s.postmortem.column, width: "72px" },
        { key: "state", header: s.table.state, width: "96px", align: "right" },
      ]}
      rows={incidents.map((x) => {
        const tone = SEVERITY_TONE[x.severity] ?? "";
        const live = isActive(x.state);
        return {
          key: x.id,
          href: paths.incident(x.id),
          cells: {
            incident: (
              <span className="two">
                <b>{x.subjectName}</b>
                <small>
                  {s.subjectType[x.subjectType] ?? x.subjectType}
                  {x.subjectNamespace && ` · ${x.subjectNamespace}`}
                  {x.source === "detector" && x.detector && ` · ${fill(s.fromDetectorShort, { name: t.ui.notify.cond.builtin.names[x.detector.key] ?? x.detector.key })}`}
                </small>
              </span>
            ),
            severity: <Tag tone={tone} strong={severityStrong(x.severity)}>{s.severity[x.severity] ?? x.severity}</Tag>,
            // 复发过的：下面写复发几次、最近一次什么时候（列表按最近一次排）
            started:
              x.recurrence > 0 ? (
                <span className="two">
                  <span className="num">{shortDateTime(x.startedAt, now)}</span>
                  <small className={live ? "hot" : undefined}>{fill(s.table.lastActive, { n: x.recurrence, at: shortDateTime(x.lastActiveAt, now) })}</small>
                </span>
              ) : (
                <span className="num">{shortDateTime(x.startedAt, now)}</span>
              ),
            duration: <span className={`num${live ? " hot" : ""}`}>{activeDurationText(x, s.duration, s.table.episodesSum)}</span>,
            // 条件 / 自带检测开的事件按严重度定级：峰值风险是换算的常数，不当风险画
            risk:
              x.riskBasis === "severity" ? (
                <span className="mut2 sm">{s.table.riskBySeverity}</span>
              ) : (
                <MeterValue value={x.peakRisk} tone={RISK_TONE[x.peakRiskLevel] ?? ""}>
                  {Math.round(x.peakRisk)}
                </MeterValue>
              ),
            owner: x.owner ? (
              <span>{x.owner.name || s.owner.someone}</span>
            ) : live ? (
              // 进行中没人认领：标红，带上通知发出去多久了
              <span className="hot">{x.waitingSeconds != null ? fill(s.owner.waitingShort, { d: durationLabel(x.waitingSeconds, s.duration) }) : s.owner.none}</span>
            ) : (
              <span className="mut2">{x.ownerStatus === "plan_recovered" ? s.owner.planRecoveredShort : x.ownerStatus === "self_recovered" ? s.owner.selfRecovered : "—"}</span>
            ),
            postmortem: x.postmortemStatus ? <span className={x.postmortemStatus === "none" ? "hot" : x.postmortemStatus === "skipped" ? "mut2" : undefined}>{s.postmortem.status[x.postmortemStatus] ?? x.postmortemStatus}</span> : <span className="mut2">—</span>,
            state: <Tag tone={live ? "crit" : ""}>{s.state[x.state] ?? x.state}</Tag>,
          },
        };
      })}
    />
  );
}
