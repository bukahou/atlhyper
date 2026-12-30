"use client";

import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { notifyPolicyQuery, saveNotifyPolicyMutation } from "@/queries/notify";
import { notifyReceiversQuery } from "@/queries/notify-routing";
import { NOTIFY_POLICY_RANGES, policyNumberDraft, policyNumberProblems, policyWithNumbers, type NotifyPolicyNumberField } from "@/lib/notify-policy-input";
import { notifyFailureText } from "@/lib/notify-failure";
import { NOTIFY_SEVERITIES, type NotifyPolicy, type NotifyReceiver } from "@/types/notify";
import { MOCK_NOTIFY_POLICY, MOCK_NOTIFY_RECEIVERS } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { Btn, Chip, Seg, Skeleton, Switch } from "@/ui/primitives/basic";
import { Card, Note } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import type { Mode } from "./mode";
import { LoadFailed, type FailedQuery } from "@/ui/states/LoadFailed";
import type { UseQueryResult } from "@tanstack/react-query";

export function PolicyTab({ mode }: { mode: Mode }) {
  const real = mode === "real";
  const policy = useQuery(notifyPolicyQuery(real));
  const receivers = useQuery(notifyReceiversQuery(real));
  if (!real) return <PolicyForm saved={MOCK_NOTIFY_POLICY} receivers={{ data: MOCK_NOTIFY_RECEIVERS }} real={false} />;
  return <QueryBlock query={policy}>{(p) => <PolicyForm key={JSON.stringify(p)} saved={p} receivers={receivers} real />}</QueryBlock>;
}

function PolicyForm({ saved, receivers, real }: { saved: NotifyPolicy; receivers: Pick<UseQueryResult<NotifyReceiver[]>, "data"> & Partial<FailedQuery>; real: boolean }) {
  const { t } = useI18n();
  const n = t.notifications;
  const p = n.policy;
  const [form, setForm] = useState(saved);
  const [numbers, setNumbers] = useState(() => policyNumberDraft(saved));
  const [touched, setTouched] = useState(false);
  const save = useMutation(saveNotifyPolicyMutation());
  const problems = policyNumberProblems(numbers);
  const dirty = JSON.stringify(form) !== JSON.stringify(saved) || JSON.stringify(numbers) !== JSON.stringify(policyNumberDraft(saved));
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    save.mutate(policyWithNumbers(form, numbers), {
      onSuccess: () => toast(p.savedToast),
      onError: (e) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors, t.ui.join.paren)}`),
    });
  };
  const sw = (key: "incidentAlertsEnabled" | "notifyResolved" | "k8sEventAlertsEnabled") => (
    <Switch on={form[key]} label={p[key]} onChange={real ? (v) => setForm({ ...form, [key]: v }) : undefined} />
  );
  const num = (field: NotifyPolicyNumberField) => (
    <span className="row" style={{ flex: "none" }}>
      <input className="input" style={{ width: 110 }} inputMode="numeric" disabled={!real} value={numbers[field]} onChange={(e) => setNumbers({ ...numbers, [field]: e.target.value })} aria-label={p[field]} />
      {field !== "warningFlapThreshold" && <span className="xs mut2">{n.seconds}</span>}
    </span>
  );
  const row = (title: string, hint: string, control: React.ReactNode) => (
    <div className="pr">
      <span>
        <b className="w5">{title}</b>
        <small>{hint}</small>
      </span>
      {control}
    </div>
  );
  const toggleReceiver = (id: number) =>
    setForm({ ...form, defaultReceiverIds: form.defaultReceiverIds.includes(id) ? form.defaultReceiverIds.filter((x) => x !== id) : [...form.defaultReceiverIds, id] });
  return (
    <>
      <div className="pol-cards">
      <Card title={p.incidentSection}>
        <div className="card-bd pol">
          {row(p.incidentAlertsEnabled, p.incidentAlertsEnabledHint, sw("incidentAlertsEnabled"))}
          {row(p.notifyResolved, p.notifyResolvedHint, sw("notifyResolved"))}
          {row(p.minSeverity, p.minSeverityHint, <Seg label={p.minSeverity} value={form.minSeverity} disabled={!real} onChange={(v) => setForm({ ...form, minSeverity: v })} options={NOTIFY_SEVERITIES.map((s) => ({ value: s, label: n.severity[s] }))} />)}
          {row(p.warningFlapThreshold, p.warningFlapThresholdHint, num("warningFlapThreshold"))}
          {row(p.k8sEventAlertsEnabled, p.k8sEventAlertsEnabledHint, sw("k8sEventAlertsEnabled"))}
        </div>
      </Card>
      <Card title={p.timingSection}>
        <div className="card-bd pol">
          {row(p.groupWaitSeconds, p.groupWaitSecondsHint, num("groupWaitSeconds"))}
          {row(p.groupIntervalSeconds, p.groupIntervalSecondsHint, num("groupIntervalSeconds"))}
          {row(p.repeatIntervalSeconds, p.repeatIntervalSecondsHint, num("repeatIntervalSeconds"))}
          {row(p.reoccurWindowSeconds, p.reoccurWindowSecondsHint, num("reoccurWindowSeconds"))}
          {row(p.reoccurSettleSeconds, p.reoccurSettleSecondsHint, num("reoccurSettleSeconds"))}
          {row(p.reoccurNoticeIntervalSeconds, p.reoccurNoticeIntervalSecondsHint, num("reoccurNoticeIntervalSeconds"))}
          {row(
            p.defaultReceivers,
            p.defaultReceiversHint,
            !receivers.data ? (
              // 没取到时不说「还没有接收人」；已经选好的照原样保存
              receivers.refetch && receivers.error ? <LoadFailed query={{ error: receivers.error, refetch: receivers.refetch }} line /> : <Skeleton width="40%" />
            ) : receivers.data.length === 0 ? (
              <span className="xs mut2">{p.noReceiversYet}</span>
            ) : (
              <span className="chips">
                {receivers.data.map((r) => (
                  <Chip key={r.id} on={form.defaultReceiverIds.includes(r.id)} onClick={real ? () => toggleReceiver(r.id) : undefined}>{r.name}</Chip>
                ))}
              </span>
            ),
          )}
        </div>
      </Card>
      </div>
      {touched && problems.length > 0 && (
        <Note tone="crit">{problems.map((f) => `${p[f]}${t.ui.join.colon}${fill(n.rangeError, NOTIFY_POLICY_RANGES[f])}`).join(t.ui.join.clause)}</Note>
      )}
      <div className="row">
        {real ? (
          <>
            <Btn variant="primary" onClick={submit} disabled={!dirty || save.isPending}>{save.isPending ? t.ui.common.working : t.ui.common.save}</Btn>
            {dirty && (
              <Btn variant="ghost" onClick={() => { setForm(saved); setNumbers(policyNumberDraft(saved)); setTouched(false); }}>{t.ui.notify.discard}</Btn>
            )}
          </>
        ) : (
          <LockedAction need="notify.manage">{t.ui.common.save}</LockedAction>
        )}
      </div>
    </>
  );
}
