"use client";

/** 试一下：假想一条告警，看它会命中哪条规则、发给谁（按已保存的规则算，不真的发） */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { matchNotifyRulesMutation } from "@/queries/notify-routing";
import { clusterListQuery } from "@/queries/session";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import { notFetched } from "@/lib/view-error";
import { NOTIFY_ALERT_SOURCES, NOTIFY_SEVERITIES, type NotifyAlertSource, type NotifySeverity } from "@/types/notify";
import { fill } from "@/lib/format/template";
import { Btn, Seg } from "@/ui/primitives/basic";
import { AiLine, Field, Note } from "@/ui/primitives/layout";
import { Modal } from "@/ui/overlays/Modal";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function RuleTestModal({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const { clusterId: current } = useCurrentCluster();
  const clusters = useQuery(clusterListQuery());
  const [picked, setPicked] = useState("");
  const clusterId = picked || current; // 打开时集群可能还没取到：取到了再选上现在这个
  const [source, setSource] = useState<NotifyAlertSource>("incident");
  const [severity, setSeverity] = useState<NotifySeverity>("critical");
  const match = useMutation(matchNotifyRulesMutation());
  const result = match.data;
  return (
    <Modal title={u.tryTitle} onClose={onClose} footer={<button type="button" className="btn" onClick={onClose}>{t.ui.common.close}</button>}>
      <p className="sm mut">{n.rules.matchHint}</p>
      <Field label={n.rules.matchCluster}>
        <select className="input" value={clusterId} onChange={(e) => setPicked(e.target.value)}>
          {(clusters.data ?? []).map((c) => <option key={c.clusterId} value={c.clusterId}>{c.clusterId}</option>)}
        </select>
        {notFetched(clusters) && <LoadFailed query={clusters} line what={t.ui.states.connection.clusterUnknown} />}
      </Field>
      <Field label={n.rules.matchSource}>
        <Seg label={n.rules.matchSource} value={source} onChange={setSource} options={NOTIFY_ALERT_SOURCES.map((s) => ({ value: s, label: u.sources[s] }))} />
      </Field>
      <Field label={n.rules.matchSeverity}>
        <Seg label={n.rules.matchSeverity} value={severity} onChange={setSeverity} options={NOTIFY_SEVERITIES.map((s) => ({ value: s, label: n.severity[s] }))} />
      </Field>
      <div>
        <Btn small variant="primary" onClick={() => match.mutate({ clusterId, source, severity })} disabled={match.isPending || !clusterId}>{n.rules.matchRun}</Btn>
      </div>
      {match.isError && <Note tone="crit">{notifyFailureText(match.error, n.errors, t.ui.join.paren)}</Note>}
      {result && (
        <AiLine>
          {result.belowMinSeverity ? (
            <b>{n.rules.matchBelowMinSeverity}</b>
          ) : (
            <>
              <b>{result.matchedRule ? `${n.rules.matchedRule}${t.ui.join.colon}${result.matchedRule.name}` : n.rules.matchedDefault}</b>
              {" "}
              {result.receivers.length === 0
                ? n.rules.matchNoReceivers
                : `${n.rules.matchReceivers}${t.ui.join.colon}${result.receivers.map((r) => `${r.name}${r.enabled ? "" : fill(t.ui.join.paren, { text: n.rules.matchReceiverDisabled })}`).join(t.ui.join.list)}`}
            </>
          )}
        </AiLine>
      )}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
