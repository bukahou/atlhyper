"use client";

import { useQuery, useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { notifyRulesQuery, reorderNotifyRulesMutation, saveNotifyRuleMutation } from "@/queries/notify-routing";
import { movedRuleIds, ruleBodyFromDraft, ruleDraftFrom } from "@/lib/notify/notify-rule-input";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import type { NotifyRule } from "@/types/notify";
import { MOCK_NOTIFY_RULES } from "@/mock/notify";
import { fill } from "@/lib/format/template";
import { Btn, Switch } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { AiLine, Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { durationLabel } from "@/lib/incident/format";
import type { Mode } from "./mode";

interface Handlers {
  onEdit: (r: NotifyRule) => void;
  onDelete: (r: NotifyRule) => void;
  onTest: () => void;
}

export function RulesTab({ mode, ...h }: { mode: Mode } & Handlers) {
  const real = mode === "real";
  const rules = useQuery(notifyRulesQuery(real));
  if (!real) return <RulesView rules={MOCK_NOTIFY_RULES} real={false} {...h} />;
  return (
    <QueryBlock query={rules}>
      {(list) => <RulesView rules={list} real {...h} />}
    </QueryBlock>
  );
}

function RulesView({ rules, real, onEdit, onDelete, onTest }: { rules: NotifyRule[]; real: boolean } & Handlers) {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const save = useMutation(saveNotifyRuleMutation());
  const reorder = useMutation(reorderNotifyRulesMutation());
  const failure = (e: unknown) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors, t.ui.join.paren)}`);
  const ids = rules.map((r) => r.id);
  const what = (r: NotifyRule) =>
    [
      r.sources.length ? r.sources.map((s) => u.sources[s]).join(t.ui.join.list) : n.rules.allSources,
      fill(n.rules.minSeverityAtLeast, { severity: n.severity[r.minSeverity] }),
      r.clusterIds.length ? r.clusterIds.join(t.ui.join.list) : n.rules.allClusters,
    ].join(" · ");
  const move = (id: number, dir: "up" | "down") => {
    const next = movedRuleIds(ids, id, dir);
    if (next) reorder.mutate(next, { onError: failure });
  };
  return (
    <>
      <Card title={u.rules} aside={<Hint>{n.rules.orderHint}</Hint>}>
        {rules.length === 0 ? (
          <div className="empty">{n.rules.empty}{t.ui.join.stop + t.ui.join.sentence}{n.rules.emptyHint}</div>
        ) : (
          <Table
            label={u.rules}
            dense
            columns={[
              { key: "name", header: n.rules.name, width: "minmax(110px,1fr)", wrap: true },
              { key: "what", header: u.ruleWhat, width: "minmax(150px,1.4fr)", wrap: true },
              // 多久提醒一次写在发给谁下面：单独一列时最右边的按钮要横着滚才看得到
              { key: "to", header: u.ruleTo, width: "minmax(140px,1.3fr)", wrap: true },
              { key: "enabled", header: n.rules.enabled, width: "50px" },
              { key: "ops", header: "", width: "minmax(204px,auto)", align: "right" },
            ]}
            rows={rules.map((r, i) => ({
              key: String(r.id),
              cells: {
                // 先后就是第几个来认领，写在名字前面
                name: <span className="rule-nm"><span className="num mut2">{i + 1}</span><b className="w5">{r.name}</b></span>,
                what: r.unreadable ? <span className="t-warn">{n.rules.unreadable}</span> : what(r),
                to: (
                  <span className="stack">
                    {r.receiverIds.length ? <span>{[...r.receivers.map((x) => x.name), ...r.missingReceiverIds.map((id) => fill(n.rules.unknownReceiver, { id }))].join(t.ui.join.list)}</span> : <span className="mut2">{n.rules.noReceivers}</span>}
                    <span className="sm mut2">{`${u.ruleRepeat}${t.ui.join.colon}${r.repeatIntervalSeconds === null ? n.rules.timingUseGlobal : durationLabel(r.repeatIntervalSeconds, t.ui.incidents.duration)}`}</span>
                  </span>
                ),
                enabled: (
                  <Switch
                    on={r.enabled}
                    label={r.enabled ? t.ui.common.enabled : t.ui.common.disabled}
                    onChange={real && !r.unreadable ? (v) => save.mutate({ ruleId: r.id, rule: ruleBodyFromDraft({ ...ruleDraftFrom(r), enabled: v }) }, { onError: failure }) : undefined}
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
        {t.ui.join.sentence}
        {u.tryBody}
      </AiLine>
    </>
  );
}
