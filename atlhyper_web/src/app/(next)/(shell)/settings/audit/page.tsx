"use client";

/**
 * 设置 · 审计：筛选（全部 / 只看失败 / 只看操作 / 只看读取，时间范围）、记录（分页）、展开看详情与执行结果。
 * 筛选与分页在后端。需要 audit.read；没有时整页演示数据 + 横幅（演示数据按同样的筛选条件取）。
 */
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { AuditLogItem } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { auditPageQuery } from "@/queries/admin";
import type { AuditPageFilter } from "@/queries/keys";
import { mockAuditPage } from "@/mock/audit";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { FilterBar } from "@/ui/primitives/FilterBar";
import type { Tone } from "@/types/tone";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { auditTargetText } from "@/ui/settings/audit-target";
import { AuditDetail } from "./_parts/AuditDetail";

const PAGE = 50;
type Filter = "all" | "failed" | "operation" | "read";
type Range = "day" | "week" | "month" | "all";
const RANGE_HOURS: Record<Range, number | null> = { day: 24, week: 24 * 7, month: 24 * 30, all: null };
// 指令状态的标签色：失败、超时标红；结果未知（可能已执行、结果没记下来）标黄，要人去看
const COMMAND_STATUS_TONE: Partial<Record<string, Tone>> = { failed: "crit", timeout: "crit", unknown: "warn" };

export default function AuditPage() {
  const { t } = useI18n();
  const a = t.ui.audit;
  const mode = useSettingsMode("audit");
  const real = mode === "real";
  const [filter, setFilter] = useState<Filter>("all");
  const [range, setRange] = useState<Range>("week");
  const [offset, setOffset] = useState(0);
  const [openId, setOpenId] = useState<number | null>(null);
  // 时间范围的起点跟着分钟走：每分钟往前挪一次（查询键随之变化，列表保持新鲜）
  const now = useNow(60_000);
  const minute = Math.floor(now.getTime() / 60_000) * 60_000;
  const query: AuditPageFilter = useMemo(() => {
    const hours = RANGE_HOURS[range];
    return {
      ...(filter === "failed" ? { success: false } : {}),
      ...(filter === "operation" || filter === "read" ? { kind: filter } : {}),
      ...(hours ? { since: new Date(minute - hours * 3600_000).toISOString() } : {}),
      limit: PAGE,
      offset,
    };
  }, [filter, range, offset, minute]);
  const page = useQuery(auditPageQuery(query, real));
  const demo = useMemo(() => mockAuditPage(query), [query]);

  const choose = (next: Filter) => {
    setFilter(next);
    setOffset(0);
  };
  const filters = (
    <FilterBar
      groups={[
        { key: "what", label: a.filterLabel, value: filter, options: (["all", "failed", "operation", "read"] as const).map((f) => ({ value: f, label: a.filters[f] })), onChange: (v) => choose(v as Filter) },
        { key: "time", label: a.colTime, value: range, options: (["all", "day", "week", "month"] as const).map((r) => ({ value: r, label: a.ranges[r] })), onChange: (v) => { setRange(v as Range); setOffset(0); } },
      ]}
    />
  );

  const records = (items: AuditLogItem[], total: number, retentionDays: number) => (
    <Card title={a.title} aside={<Hint>{retentionDays > 0 ? fill(a.asideRetention, { days: retentionDays }) : a.aside}</Hint>}>
      {items.length === 0 ? (
        <div className="empty">{a.empty}</div>
      ) : (
        <>
          <Records items={items} real={real} openId={openId} onToggle={(id) => setOpenId(openId === id ? null : id)} />
          {total > PAGE && (
            <div className="row" style={{ padding: "10px 16px 14px" }}>
              <Btn small onClick={() => setOffset(Math.max(0, offset - PAGE))} disabled={offset === 0}>{t.ui.notify.prev}</Btn>
              <span className="xs mut2">{fill(t.ui.notify.pageOf, { from: offset + 1, to: Math.min(total, offset + PAGE), total })}</span>
              <Btn small onClick={() => setOffset(offset + PAGE)} disabled={offset + PAGE >= total}>{t.ui.notify.next}</Btn>
            </div>
          )}
        </>
      )}
    </Card>
  );

  return (
    <SettingsFrame section="audit" mode={mode}>
      {filters}
      {real ? <QueryBlock query={page}>{(p) => records(p.items, p.total, p.retentionDays)}</QueryBlock> : records(demo.items, demo.total, demo.retentionDays)}
    </SettingsFrame>
  );
}

function Records({ items, real, openId, onToggle }: { items: AuditLogItem[]; real: boolean; openId: number | null; onToggle: (id: number) => void }) {
  const { t } = useI18n();
  const a = t.ui.audit;
  const now = useNow(60_000);
  const label = (map: Record<string, string>, key: string) => map[key] ?? key;
  // 做了什么：工具调用写工具名；集群操作写具体哪一种（调副本数、重启…）；其余照「动作 + 对象种类」
  const whatText = (log: AuditLogItem) => {
    if (log.action === "confirm") return a.confirmedIdentity;
    if (log.action === "change_email" || log.action === "reregister") return a.actions[log.action]; // 已经是一整句，不接对象
    if (log.foldedCount) return fill(a.folded, { n: log.foldedCount });
    if (log.tool && a.toolCall[log.resource]) return fill(a.toolCall[log.resource], { tool: t.ui.ask.tools[log.tool] ?? log.tool });
    const action = log.operation && a.operations[log.operation] ? a.operations[log.operation] : label(a.actions, log.action);
    return fill(a.what, { action, resource: label(a.resources, log.resource) }).trim();
  };
  return (
    <Table
      label={a.title}
      columns={[
        { key: "time", header: a.colTime, width: "110px" },
        { key: "who", header: a.colWho, width: "minmax(90px,.8fr)" },
        { key: "what", header: a.colWhat, width: "minmax(160px,1.5fr)", wrap: true },
        { key: "target", header: a.colTarget, width: "minmax(160px,1.5fr)", wrap: true },
        { key: "result", header: a.colResult, width: "90px" },
        { key: "from", header: a.colFrom, width: "64px", align: "right" },
      ]}
      rows={items.map((log) => ({
        key: String(log.id),
        open: openId === log.id,
        onClick: () => onToggle(log.id),
        after: openId === log.id ? <AuditDetail log={log} real={real} /> : undefined,
        cells: {
          time: <span className="num">{shortDateTime(log.timestamp, now)}</span>,
          who: log.username || <span className="mut2">{log.source === "cli" ? a.onServer : a.nobody}</span>,
          what: whatText(log),
          // 对象：命名空间 / 名字（类型已在「做了什么」里）；记不出来的写 —
          target: log.target ? <TargetCell target={log.target} named={log.targetName} subjectTypes={t.ui.incidents.subjectType} /> : <span className="mut2">—</span>,
          // 下发了指令的按指令的执行结果显示（请求被接受不等于执行成功）；其余按请求本身
          result: log.commandStatus ? (
            <Tag tone={COMMAND_STATUS_TONE[log.commandStatus] ?? ""}>{a.commandStatus[log.commandStatus]}</Tag>
          ) : log.success ? (
            <Tag>{a.ok}</Tag>
          ) : (
            <Tag tone="crit">{a.fail}</Tag>
          ),
          from: <span className="mut2">{label(a.sources, log.source)}</span>,
        },
      }))}
    />
  );
}

/** 「对象」：条件名 / 事件主体（后端给了时），编号写在下面一行小字 */
function TargetCell({ target, named, subjectTypes }: { target: NonNullable<AuditLogItem["target"]>; named: AuditLogItem["targetName"]; subjectTypes: Record<string, string> }) {
  const x = auditTargetText(target, named, subjectTypes);
  return (
    <span>
      <span className={x.id ? "" : "mono"}>{x.main}</span>
      {x.id && <small className="mono mut2" style={{ display: "block" }}>{x.id}</small>}
    </span>
  );
}
