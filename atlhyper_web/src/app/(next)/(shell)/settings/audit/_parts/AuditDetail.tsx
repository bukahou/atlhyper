"use client";

/** 展开一行：请求、用时、来源地址；下发过指令的，取执行结果（按失败类别说原因，不显示原始错误）；批准方案的写那一刻缺的几项（码由后端给） */
import { useQuery } from "@tanstack/react-query";
import type { CommandStatus } from "@/api/commands";
import type { AuditLogItem } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { commandStatusQuery } from "@/queries/admin";
import { MOCK_COMMAND_STATUS } from "@/mock/audit";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { gapsList } from "@/ui/plans/gaps-text";
import { Kv } from "@/ui/primitives/layout";

export function AuditDetail({ log, real }: { log: AuditLogItem; real: boolean }) {
  const { t } = useI18n();
  const d = t.ui.audit.detail;
  const a = t.ui.audit;
  const now = useNow(60_000);
  const commandId = log.commandId ?? "";
  const command = useQuery(commandStatusQuery(commandId, real));
  const duration = (ms: number) => (ms >= 1000 ? fill(a.seconds, { n: (ms / 1000).toFixed(1) }) : fill(a.ms, { n: ms }));

  // AtlHyper 自己执行没做成的、登录与成员管理没做成的，记的是原因代码；其余（与以前的）是原文
  const errorText = (raw: string) => (t.ui.states.viewErrors as Record<string, string>)[raw] ?? (a.externalLogin as Record<string, string>)[raw] ?? a.addMembers[raw] ?? (t.ui.incidents.plans.held as Record<string, string>)[raw] ?? (t.ui.incidents.plans.errors as Record<string, string>)[raw] ?? raw;
  const commandRows = (): [string, React.ReactNode][] => {
    if (!commandId) return [];
    const status: CommandStatus | null | undefined = real ? command.data : MOCK_COMMAND_STATUS;
    if (!status) {
      const text = status === null ? d.missing : command.isError ? d.failed : d.loading;
      return [[d.command, <span className="mut2" key="c">{text}</span>]];
    }
    const label = a.commandStatus[status.status];
    const took = status.startedAt && status.finishedAt ? fill(d.took, { status: label, time: duration(Date.parse(status.finishedAt) - Date.parse(status.startedAt)) }) : label;
    const reason = status.result && !status.result.success ? (a.failCodes as Record<string, string>)[status.result.code ?? "failed"] ?? a.failCodes.failed : "";
    const rows: [string, React.ReactNode][] = [[d.command, reason ? `${took}${t.ui.join.stop}${t.ui.join.sentence}${reason}` : took]];
    if (status.clusterId) rows.push([d.target, fill(d.clusterAgent, { cluster: status.clusterId })]);
    return rows;
  };

  return (
    <div className="logdetail auditd">
      <Kv
        rows={[
          ...commandRows(),
          ...(log.foldedCount ? [[d.foldedSpan, `${shortDateTime(log.timestamp, now)} – ${shortDateTime(new Date(Date.parse(log.timestamp) + log.durationMs).toISOString(), now)}`] as [string, React.ReactNode]] : []),
          ...(log.path ? [[d.request, <span className="mono" key="r">{`${log.method} ${log.path}`}</span>] as [string, React.ReactNode]] : []),
          ...(log.requestSummary ? [[d.body, <span className="mono" key="b">{log.requestSummary}</span>] as [string, React.ReactNode]] : []),
          ...(log.planGaps ? [[d.planGaps, log.planGaps.length > 0 ? gapsList(log.planGaps, t.ui.incidents.plans.gaps) : d.planGapsNone] as [string, React.ReactNode]] : []),
          [d.httpStatus, <span className="num" key="s">{log.status}</span>],
          ...(log.errorMessage ? [[d.error, errorText(log.errorMessage)] as [string, React.ReactNode]] : []),
          ...(log.foldedCount ? [] : [[d.duration, duration(log.durationMs)] as [string, React.ReactNode]]),
          ...(log.ip ? [[d.ip, <span className="mono" key="i">{log.ip}</span>] as [string, React.ReactNode]] : []),
        ]}
      />
    </div>
  );
}
