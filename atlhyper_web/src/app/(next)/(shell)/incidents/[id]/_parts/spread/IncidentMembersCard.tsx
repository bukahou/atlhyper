"use client";

/**
 * 成员：名字（点开到对应的资源 / 节点页）、风险最高的那个标出来、K8s 状态（正在被删除等后端给的代码写成话，悬停看原值）、重启次数、风险（百分制，后端给）。
 * 事件开始后才建的 Pod（后端判）：名字下写明之前的重启看不到，重启数悬停同一句
 * 条件 / 自带检测开的事件（riskBasis = severity）没有风险列：成员的风险是引擎另打的分，与这起事件的严重度对不上
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { fillTemplate, memberRebuiltNote, memberStatusText } from "@/lib/incident/view-format";
import { shortDateTime } from "@/lib/format/time";
import type { Tone } from "@/types/tone";
import { MeterValue, Tag, UiLink } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { memberHref } from "@/ui/incidents/links";
import { Fold } from "../Fold";

const STATUS_TONE: Record<string, Tone> = { ok: "", pending: "warn", bad: "crit" };

/** 成员状态：写成话的悬停看原值 */
function MemberStatus({ status, tone, texts }: { status: string; tone: IncidentDetail["members"][number]["statusTone"]; texts: IncidentDetailTranslations }) {
  const text = status ? memberStatusText(status, texts) : "—";
  return (
    <span title={text !== status && status ? status : undefined}>
      <Tag tone={STATUS_TONE[tone] ?? ""}>{text}</Tag>
    </span>
  );
}

export function IncidentMembersCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const d = t.aiops.detail;
  const now = new Date();
  return (
    <Fold title={fillTemplate(d.membersTitle, { count: detail.members.length })} aside={<span className="mono">{detail.members.slice(0, 3).map((m) => m.name).join(" · ")}</span>}>
      {detail.members.length === 0 ? (
        <div className="empty">{d.noMembers}</div>
      ) : (
        <Table
          label={d.membersTitle}
          columns={[
            { key: "name", header: d.colName, width: "minmax(140px,1.4fr)" },
            { key: "status", header: d.colStatus, width: "minmax(80px,auto)" },
            { key: "restarts", header: d.colRestarts, width: "48px", align: "right" },
            ...(detail.riskBasis === "severity" ? [] : [{ key: "risk", header: d.colRisk, width: "minmax(90px,1fr)" }]),
          ]}
          rows={detail.members.map((m) => {
            const rebuilt = memberRebuiltNote(m, d, (iso) => shortDateTime(iso, now));
            const href = m.present ? memberHref(m.entityType, m.namespace, m.name, m.host) : null;
            const name = (
              <span className="two">
                <b className="mono">{m.name}</b>
                <small>
                  {m.entityType}
                  {m.isLead && <> · {d.leadBadge}</>}
                  {rebuilt && <> · {rebuilt}</>}
                </small>
              </span>
            );
            return {
              key: m.entityKey,
              cells: {
                name: href ? <UiLink href={href}>{name}</UiLink> : name,
                status: m.present ? <MemberStatus status={m.status} tone={m.statusTone} texts={d} /> : <Tag>{d.memberGone}</Tag>,
                restarts: (
                  <span className="num" title={rebuilt ?? undefined}>
                    {m.restarts ?? "—"}
                    {rebuilt && "*"}
                  </span>
                ),
                risk: <MeterValue value={m.rFinal} tone={m.isLead ? "crit" : ""}>{Math.round(m.rFinal)}</MeterValue>,
              },
            };
          })}
        />
      )}
    </Fold>
  );
}
