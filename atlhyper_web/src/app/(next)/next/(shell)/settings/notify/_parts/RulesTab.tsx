"use client";

import { useQuery, useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { notifyReceiversQuery, notifyRulesQuery, reorderNotifyRulesMutation, saveNotifyRuleMutation } from "@/queries/notify-routing";
import { movedRuleIds, ruleBodyFromDraft, ruleDraftFrom } from "@/lib/notify-rule-input";
import { notifyFailureText } from "@/lib/notify-failure";
import type { NotifyReceiver, NotifyRule } from "@/types/notify";
import { MOCK_NOTIFY_RECEIVERS, MOCK_NOTIFY_RULES } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { Btn, Switch } from "@/ui/primitives/basic";
import { AiLine, Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { secondsText } from "./format";
import type { Mode } from "./mode";

interface Handlers {
  onEdit: (r: NotifyRule) => void;
  onDelete: (r: NotifyRule) => void;
  onTest: () => void;
}

export function RulesTab({ mode, ...h }: { mode: Mode } & Handlers) {
  const real = mode === "real";
  const rules = useQuery(notifyRulesQuery(real));
  const receivers = useQuery(notifyReceiversQuery(real));
  if (!real) return <RulesView rules={MOCK_NOTIFY_RULES} receivers={MOCK_NOTIFY_RECEIVERS} real={false} {...h} />;
  return (
    <QueryBlock query={rules}>
      {(list) => <RulesView rules={list} receivers={receivers.data ?? []} real {...h} />}
    </QueryBlock>
  );
}

function RulesView({ rules, receivers, real, onEdit, onDelete, onTest }: { rules: NotifyRule[]; receivers: NotifyReceiver[]; real: boolean } & Handlers) {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const save = useMutation(saveNotifyRuleMutation());
  const reorder = useMutation(reorderNotifyRulesMutation());
  const failure = (e: unknown) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors)}`);
  const ids = rules.map((r) => r.id);
  const nameOf = (id: number) => receivers.find((r) => r.id === id)?.name ?? fill(n.rules.unknownReceiver, { id });
  const what = (r: NotifyRule) =>
    [
      r.sources.length ? r.sources.map((s) => u.sources[s]).join("、") : n.rules.allSources,
      fill(n.rules.minSeverityAtLeast, { severity: n.severity[r.minSeverity] }),
      r.clusterIds.length ? r.clusterIds.join("、") : n.rules.allClusters,
    ].join(" · ");
  const move = (id: number, dir: "up" | "down") => {
    const next = movedRuleIds(ids, id, dir);
    if (next) reorder.mutate(next, { onError: failure });
  };
  return (
    <>
      <Card title={u.rules} aside={<span>{n.rules.orderHint}</span>}>
        {rules.length === 0 ? (
          <div className="empty">{n.rules.empty}。{n.rules.emptyHint}</div>
        ) : (
          <Table
            label={u.rules}
            columns={[
              { key: "pos", header: "#", width: "24px" },
              { key: "name", header: n.rules.name, width: "minmax(140px,1.1fr)" },
              { key: "what", header: u.ruleWhat, width: "minmax(200px,1.6fr)", wrap: true },
              { key: "to", header: u.ruleTo, width: "minmax(140px,1.1fr)", wrap: true },
              { key: "repeat", header: u.ruleRepeat, width: "minmax(100px,.9fr)" },
              { key: "enabled", header: n.rules.enabled, width: "50px" },
              { key: "ops", header: "", width: "minmax(170px,auto)", align: "right" },
            ]}
            rows={rules.map((r, i) => ({
              key: String(r.id),
              cells: {
                pos: <span className="num">{i + 1}</span>,
                name: <b className="w5">{r.name}</b>,
                what: what(r),
                to: r.receiverIds.length ? r.receiverIds.map(nameOf).join("、") : <span className="mut2">{n.rules.noReceivers}</span>,
                repeat: <span className="mut2">{r.repeatIntervalSeconds === null ? n.rules.timingUseGlobal : secondsText(r.repeatIntervalSeconds, u.duration)}</span>,
                enabled: (
                  <Switch
                    on={r.enabled}
                    label={r.enabled ? t.ui.common.enabled : t.ui.common.disabled}
                    onChange={real ? (v) => save.mutate({ ruleId: r.id, rule: ruleBodyFromDraft({ ...ruleDraftFrom(r), enabled: v }) }, { onError: failure }) : undefined}
                  />
                ),
                ops: real ? (
                  <span className="row" style={{ justifyContent: "flex-end" }}>
                    <Btn small variant="ghost" onClick={() => move(r.id, "up")} disabled={i === 0} title={n.rules.moveUp}>↑</Btn>
                    <Btn small variant="ghost" onClick={() => move(r.id, "down")} disabled={i === rules.length - 1} title={n.rules.moveDown}>↓</Btn>
                    <Btn small onClick={() => onEdit(r)}>{t.ui.common.edit}</Btn>
                    <Btn small variant="ghost" onClick={() => onDelete(r)}>{t.ui.common.delete}</Btn>
                  </span>
                ) : (
                  <LockedAction need="notify.manage">{t.ui.common.edit}</LockedAction>
                ),
              },
            }))}
          />
        )}
      </Card>
      <AiLine action={real ? <Btn small onClick={onTest}>{u.tryIt}</Btn> : <LockedAction need="notify.manage">{u.tryIt}</LockedAction>}>
        <b>{u.tryLead}</b>
        {u.tryBody}
      </AiLine>
    </>
  );
}
