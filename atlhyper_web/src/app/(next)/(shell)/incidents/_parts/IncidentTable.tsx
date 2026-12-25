"use client";

/**
 * 全部事件：主体名与类型、严重度、开始（复发过的另写复发几次与最近一次）、实际出问题的时长（后端给的各段相加）、峰值风险（百分制，后端给）、状态。点一行打开那起事件。
 * 同一时刻一起出问题的一组只占一行（代表那一起，后端折叠好并带上组里各起）：下面一行「另有 N 起同时发生」，点开列出其余几起。
 * 计划内的中断：名字旁带「计划内」标、下面写原因，严重度与状态都用灰的、峰值风险不标红（不当故障标）。
 * 拓扑归并的源头同样只占一行：下面一行「受影响 N 起」（N 是后端给的 linkedCount），点开列出归到它下面的各起（后端带的 impacted）。
 */
import { useState } from "react";
import type { Incident } from "@/api/aiops";
import { listFoldText } from "@/lib/incident/cogroup";
import { expectedCause, incidentTones } from "@/lib/incident/expected";
import { listImpactedFoldText } from "@/lib/incident/linked";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { activeDurationText, durationLabel, incidentStateText, isActive, isPlanned, SEVERITY_TONE } from "@/ui/incidents/format";
import { MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Table, type Row } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

/** 峰值风险的颜色按后端给的等级（⛔ 不在前端按分数分档） */
const RISK_TONE: Record<string, Tone> = { critical: "crit", high: "crit", medium: "warn" };

export function IncidentTable({ incidents, label }: { incidents: Incident[]; label: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const planned = t.ui.expected;
  const now = useNow(60_000);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  type FoldMember = { incidentId: string; subject: string; subjectType: string; subjectName?: string; state: string; severity: string };
  // 一行下面的折叠行（点开 / 收起），展开时列出那几起：同组的代表下面「另有 N 起同时发生」，源头下面「受影响 N 起」
  const fold = (x: Incident, kind: "group" | "linked", text: string, members: FoldMember[]): Row[] => {
    if (!text) return [];
    const openKey = `${x.id}:${kind}`;
    const expanded = !!open[openKey];
    const rows: Row[] = [
      {
        key: `${x.id}-${kind}-fold`,
        onClick: () => setOpen((o) => ({ ...o, [openKey]: !expanded })),
        cells: { incident: <small className="mut2">{text} · {expanded ? s.coGroup.collapse : s.coGroup.expand}</small> },
      },
    ];
    if (!expanded) return rows;
    for (const m of members) {
      if (m.incidentId === x.id) continue;
      rows.push({
        key: `${x.id}-${kind}-${m.incidentId}`,
        href: paths.incident(m.incidentId),
        cells: {
          incident: (
            <span className="two">
              <span>{m.subjectName || m.subject}</span>
              <small>{s.subjectType[m.subjectType] ?? m.subjectType}</small>
            </span>
          ),
          severity: <Tag tone={SEVERITY_TONE[m.severity] ?? ""}>{s.severity[m.severity] ?? m.severity}</Tag>,
          state: <Tag tone={isActive(m.state) ? "crit" : ""}>{s.state[m.state] ?? m.state}</Tag>,
        },
      });
    }
    return rows;
  };
  const foldRows = (x: Incident): Row[] => [
    ...fold(x, "group", listFoldText(x.coGroup, s.coGroup), x.coGroup?.members ?? []),
    ...fold(x, "linked", listImpactedFoldText(x, s.linked.fold), x.impacted ?? []),
  ];
  return (
    <Table
      label={label}
      dense
      columns={[
        { key: "incident", header: s.table.incident, width: "minmax(200px,2.2fr)" },
        { key: "severity", header: s.table.severity, width: "72px" },
        { key: "started", header: s.table.started, width: "150px" },
        { key: "duration", header: s.table.duration, width: "minmax(130px,1fr)" },
        { key: "risk", header: s.table.risk, width: "minmax(110px,1fr)" },
        { key: "owner", header: s.owner.column, width: "minmax(130px,1.1fr)" },
        { key: "postmortem", header: s.postmortem.column, width: "72px" },
        { key: "state", header: s.table.state, width: "134px", align: "right" },
      ]}
      rows={incidents.flatMap((x) => {
        const tone = incidentTones(x);
        const live = isActive(x.state);
        const main: Row = {
          key: x.id,
          href: paths.incident(x.id),
          cells: {
            incident: (
              <span className="two">
                {isPlanned(x) ? (
                  <span className="inc-name">
                    <b>{x.subjectName}</b>
                    <Tag tone="acc">{planned.tag}</Tag>
                  </span>
                ) : (
                  <b>{x.subjectName}</b>
                )}
                <small>
                  {isPlanned(x) && x.expected && `${expectedCause(x.expected, planned)} · `}
                  {s.subjectType[x.subjectType] ?? x.subjectType}
                  {x.subjectNamespace && ` · ${x.subjectNamespace}`}
                  {x.source === "detector" && x.detector && ` · ${fill(s.fromDetectorShort, { name: t.ui.notify.cond.builtin.names[x.detector.key] ?? x.detector.key })}`}
                </small>
              </span>
            ),
            severity: <Tag tone={tone.severity} strong={tone.strong}>{s.severity[x.severity] ?? x.severity}</Tag>,
            // 复发过的：下面写复发几次、最近一次什么时候（列表按最近一次排）
            started:
              x.recurrence > 0 ? (
                <span className="two">
                  <span className="num">{shortDateTime(x.startedAt, now)}</span>
                  <small className={tone.hot ? "hot" : undefined}>{fill(s.table.lastActive, { n: x.recurrence, at: shortDateTime(x.lastActiveAt, now) })}</small>
                </span>
              ) : (
                <span className="num">{shortDateTime(x.startedAt, now)}</span>
              ),
            duration: <span className={`num${tone.hot ? " hot" : ""}`}>{activeDurationText(x, s.duration, s.table.episodesSum, s.table.endUnknown)}</span>,
            // 条件 / 自带检测开的事件按严重度定级：峰值风险是换算的常数，不当风险画
            risk:
              x.riskBasis === "severity" ? (
                <span className="mut2 sm">{s.table.riskBySeverity}</span>
              ) : (
                <MeterValue value={x.peakRisk} tone={isPlanned(x) ? "" : (RISK_TONE[x.peakRiskLevel] ?? "")}>
                  {Math.round(x.peakRisk)}
                </MeterValue>
              ),
            owner: x.owner ? (
              <span>{x.owner.awaiting ? fill(s.owner.awaitingShort, { name: x.owner.name || s.owner.someone }) : x.owner.name || s.owner.someone}</span>
            ) : x.ownerStatus === "not_needed" ? (
              <span className="mut2">{s.owner.notNeededShort}</span>
            ) : live ? (
              // 进行中没人认领：标红，带上通知发出去多久了
              <span className="hot">{x.waitingSeconds != null ? fill(s.owner.waitingShort, { d: durationLabel(x.waitingSeconds, s.duration) }) : s.owner.none}</span>
            ) : (
              <span className="mut2">{x.ownerStatus === "plan_recovered" ? s.owner.planRecoveredShort : x.ownerStatus === "plan_unclear" ? s.owner.planUnclearShort : x.ownerStatus === "self_recovered" ? s.owner.selfRecovered : x.ownerStatus === "lost_closed" ? s.owner.lostClosedShort : "—"}</span>
            ),
            postmortem: x.postmortemStatus ? <span className={x.postmortemStatus === "none" ? "hot" : x.postmortemStatus === "skipped" ? "mut2" : undefined}>{s.postmortem.status[x.postmortemStatus] ?? x.postmortemStatus}</span> : <span className="mut2">—</span>,
            // 执行结果待核实的改动：不论事件结束没有都写在状态下面
            state:
              x.plansToVerify > 0 ? (
                <span className="two">
                  <Tag tone={tone.state}>{x.clearing ? s.stateClearing : incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state)}</Tag>
                  <small className="hot">{fill(s.plans.verify.shortCount, { n: x.plansToVerify })}</small>
                </span>
              ) : (
                <Tag tone={tone.state}>{x.clearing ? s.stateClearing : incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state)}</Tag>
              ),
          },
        };
        return [main, ...foldRows(x)];
      })}
    />
  );
}
