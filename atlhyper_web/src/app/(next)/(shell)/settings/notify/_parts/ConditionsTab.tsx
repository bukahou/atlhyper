"use client";

/**
 * 「告警条件」页签：你定的线（名称、看谁、什么情况、严重度、现在的值、启用），下方是系统自带的检测。
 * 「现在」一列由后端算好（值、离线多远、过没过线）；这里只按它画量条和上色。没有 notify.manage 时用演示数据。
 */
import Link from "next/link";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AlertCondition, ConditionList } from "@/api/conditions";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { conditionsQuery, saveConditionMutation } from "@/queries/conditions";
import { MOCK_CONDITIONS } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { SEVERITY_TONE } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { Btn, MeterValue, Switch, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { targetText, valueText, whatText } from "./condition-text";
import { toConditionInput } from "./condition-input";
import { DetectorsCard } from "./DetectorsCard";
import type { Mode } from "./mode";

export function ConditionsTab({ mode, onEdit, onDelete }: { mode: Mode; onEdit: (c: AlertCondition) => void; onDelete: (c: AlertCondition) => void }) {
  const real = mode === "real";
  const { clusterId } = useCurrentCluster();
  const list = useQuery(conditionsQuery(clusterId, real));
  return (
    <>
      {real ? (
        <QueryBlock query={list}>{(l) => <ConditionsView list={l} real onEdit={onEdit} onDelete={onDelete} />}</QueryBlock>
      ) : (
        <ConditionsView list={MOCK_CONDITIONS} real={false} onEdit={onEdit} onDelete={onDelete} />
      )}
      <DetectorsCard mode={mode} />
    </>
  );
}

function ConditionsView({ list, real, onEdit, onDelete }: { list: ConditionList; real: boolean; onEdit: (c: AlertCondition) => void; onDelete: (c: AlertCondition) => void }) {
  const { t } = useI18n();
  const c = t.ui.notify.cond;
  const sev = t.ui.incidents.severity;
  const save = useMutation(saveConditionMutation());
  const duration = (s: number) => spanText(s, t.ui.notify.duration);
  const toggle = (cond: AlertCondition, enabled: boolean) =>
    save.mutate(
      { id: cond.id, input: toConditionInput(cond, { enabled }) },
      { onSuccess: () => toast(enabled ? c.enabledToast : c.disabledToast), onError: () => toast.error(c.modal.failed) },
    );

  const now = (cond: AlertCondition) => {
    if (!cond.enabled) return <span className="mut2">{c.off}</span>;
    const cur = cond.current;
    if (!cur) return <span className={cond.targetRegrouped ? "t-warn" : "mut2"}>{cond.targetRegrouped ? c.regrouped : c.noData}</span>;
    const text = valueText(cur.value, cur.unit, c);
    const of = cur.matched > 1 ? ` · ${fill(cond.op === "lt" ? c.lowestOf : c.worstOf, { n: cur.matched })}` : "";
    return (
      <MeterValue value={Math.min(cur.ratio, 1) * 100} tone={cur.breached ? "crit" : ""}>
        {text}
        {of && <span className="mut2">{of}</span>}
      </MeterValue>
    );
  };

  return (
    <>
      <div className="ai-line">
        <Icon name="spark" className="ic" />
        <p>
          <b>{c.intro}</b>
          {c.introBody}
        </p>
      </div>
      <Card title={c.title} aside={<span>{fill(c.aside, { n: list.conditions.length })}</span>}>
        {list.conditions.length === 0 ? (
          <div className="empty">{c.empty}</div>
        ) : (
          <Table
            label={c.title}
            columns={[
              { key: "name", header: c.colName, width: "minmax(130px,1.1fr)" },
              { key: "target", header: c.colTarget, width: "minmax(130px,1fr)" },
              { key: "what", header: c.colWhat, width: "minmax(190px,1.6fr)", wrap: true },
              { key: "sev", header: c.colSeverity, width: "70px" },
              { key: "now", header: c.colNow, width: "minmax(150px,1.2fr)" },
              { key: "on", header: c.colEnabled, width: "56px" },
              { key: "ops", header: "", width: "minmax(120px,auto)", align: "right" },
            ]}
            rows={list.conditions.map((cond) => ({
              key: cond.id,
              cells: {
                name: (
                  <span className="stack">
                    <b>{cond.name}</b>
                    {cond.incidentId && <Link className="sm" href={paths.incident(cond.incidentId)}>{c.openIncident}</Link>}
                  </span>
                ),
                target:
                  cond.target.kind === "error_group" ? (
                    <span className="stack">
                      <Link href={paths.error(cond.target.name)}>{targetText(cond.target, c)}</Link>
                      {cond.targetRegrouped && (
                        <>
                          <small className="t-warn">{c.regrouped}</small>
                          <Link className="sm" href={paths.errors(cond.targetRegrouped.service)}>{fill(c.regroupedHint, { service: cond.targetRegrouped.service })}</Link>
                        </>
                      )}
                    </span>
                  ) : (
                    targetText(cond.target, c)
                  ),
                what: whatText(cond, c, duration),
                sev: <Tag tone={SEVERITY_TONE[cond.severity] ?? ""}>{sev[cond.severity] ?? cond.severity}</Tag>,
                now: now(cond),
                on: <Switch on={cond.enabled} label={`${cond.name} · ${c.colEnabled}`} disabled={!real || save.isPending} onChange={real ? (next) => toggle(cond, next) : undefined} />,
                ops: real ? (
                  <span className="row end">
                    <Btn small onClick={() => onEdit(cond)}>{c.edit}</Btn>
                    <Btn small onClick={() => onDelete(cond)}>{t.ui.common.delete}</Btn>
                  </span>
                ) : (
                  <LockedAction need="notify.manage">{c.edit}</LockedAction>
                ),
              },
            }))}
          />
        )}
      </Card>
    </>
  );
}
