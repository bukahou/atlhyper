"use client";

/**
 * 成员：名字（点开到对应的资源 / 节点页）、风险最高的那个标出来、K8s 状态、重启次数、风险（百分制，后端给）。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fillTemplate, memberStatusTone } from "@/lib/incident/view-format";
import { MeterValue, Tag, UiLink, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

const STATUS_TONE: Record<string, Tone> = { ok: "", pending: "warn", bad: "crit" };

function memberHref(type: string, namespace: string, name: string): string | null {
  switch (type) {
    case "pod":
    case "service":
    case "ingress":
      return namespace ? paths.resources(type, { namespace, name }) : null;
    case "node":
      return paths.node(name);
  }
  return null;
}

export function IncidentMembersCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const d = t.aiops.detail;
  return (
    <Card title={fillTemplate(d.membersTitle, { count: detail.members.length })} className="c5">
      {detail.members.length === 0 ? (
        <div className="empty">{d.noMembers}</div>
      ) : (
        <Table
          label={d.membersTitle}
          columns={[
            { key: "name", header: d.colName, width: "minmax(140px,1.4fr)" },
            { key: "status", header: d.colStatus, width: "minmax(80px,auto)" },
            { key: "restarts", header: d.colRestarts, width: "48px", align: "right" },
            { key: "risk", header: d.colRisk, width: "minmax(90px,1fr)" },
          ]}
          rows={detail.members.map((m) => {
            const href = memberHref(m.entityType, m.namespace, m.name);
            const name = (
              <span className="two">
                <b className="mono">{m.name}</b>
                <small>
                  {m.entityType}
                  {m.isLead && <> · {d.leadBadge}</>}
                </small>
              </span>
            );
            return {
              key: m.entityKey,
              cells: {
                name: href ? <UiLink href={href}>{name}</UiLink> : name,
                status: m.present ? <Tag tone={STATUS_TONE[memberStatusTone(m.status)] ?? ""}>{m.status || "—"}</Tag> : <Tag>{d.memberGone}</Tag>,
                restarts: <span className="num">{m.restarts ?? "—"}</span>,
                risk: <MeterValue value={m.rFinal} tone={m.isLead ? "crit" : ""}>{Math.round(m.rFinal)}</MeterValue>,
              },
            };
          })}
        />
      )}
    </Card>
  );
}
