"use client";

import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { notifyReceiversQuery, saveNotifyRuleMutation } from "@/queries/notify-routing";
import { clusterListQuery } from "@/queries/session";
import { RULE_TIMING_FIELDS, ruleBodyFromDraft, ruleDraftFrom, ruleDraftProblems } from "@/lib/notify/notify-rule-input";
import { NOTIFY_POLICY_RANGES } from "@/lib/notify/notify-policy-input";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import { notFetched } from "@/lib/view-error";
import { NOTIFY_ALERT_SOURCES, NOTIFY_SEVERITIES, type NotifyRule } from "@/types/notify";
import { fill } from "@/lib/format/template";
import { Chip, Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { ListInput } from "@/ui/primitives/ListInput";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { LoadFailed } from "@/ui/states/LoadFailed";

const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);

export function RuleModal({ editing, onClose }: { editing: NotifyRule | null; onClose: () => void }) {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const [draft, setDraft] = useState(() => ruleDraftFrom(editing ?? undefined));
  const [touched, setTouched] = useState(false);
  const receivers = useQuery(notifyReceiversQuery(true));
  const clusters = useQuery(clusterListQuery());
  const save = useMutation(saveNotifyRuleMutation());
  const problems = ruleDraftProblems(draft);
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    save.mutate(
      { ruleId: editing?.id, rule: ruleBodyFromDraft(draft) },
      {
        onSuccess: () => {
          toast(editing ? n.rules.updatedToast : n.rules.createdToast);
          onClose();
        },
        onError: (e) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors, t.ui.join.paren)}`),
      },
    );
  };
  const problemText = problems.map((p) =>
    p === "nameRequired" ? n.rules.problems.nameRequired : `${n.rules[p]}${t.ui.join.colon}${fill(n.rangeError, NOTIFY_POLICY_RANGES[p])}`,
  );
  return (
    <Modal wide title={editing ? n.rules.editTitle : n.rules.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} />}>
      <Field label={n.rules.name}>
        <input className="input" value={draft.name} placeholder={u.ruleNamePlaceholder} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
      </Field>
      <Field label={n.rules.sources} hint={n.rules.sourcesHint}>
        <div className="chips">
          {NOTIFY_ALERT_SOURCES.map((s) => (
            <Chip key={s} on={draft.sources.includes(s)} onClick={() => setDraft({ ...draft, sources: toggle(draft.sources, s) })}>{u.sources[s]}</Chip>
          ))}
        </div>
      </Field>
      <Field label={n.rules.minSeverity} hint={u.minSeverityHint}>
        <Seg label={n.rules.minSeverity} value={draft.minSeverity} onChange={(minSeverity) => setDraft({ ...draft, minSeverity })} options={NOTIFY_SEVERITIES.map((s) => ({ value: s, label: n.severity[s] }))} />
      </Field>
      <div className="field">
        <span>{n.rules.clusters}</span>
        <div className="chips">
          {(clusters.data ?? []).map((c) => (
            <Chip key={c.clusterId} on={draft.clusterIds.includes(c.clusterId)} onClick={() => setDraft({ ...draft, clusterIds: toggle(draft.clusterIds, c.clusterId) })}>{c.clusterId}</Chip>
          ))}
        </div>
        {notFetched(clusters) && <LoadFailed query={clusters} line what={t.ui.states.connection.clusterUnknown} />}
        <ListInput label={n.rules.clusters} values={draft.clusterIds.filter((id) => !(clusters.data ?? []).some((c) => c.clusterId === id))} onChange={(extra) => setDraft({ ...draft, clusterIds: [...draft.clusterIds.filter((id) => (clusters.data ?? []).some((c) => c.clusterId === id)), ...extra] })} placeholder={n.rules.addClusterPlaceholder} invalidText={n.receivers.tagInputInvalidFormat} duplicateText={n.receivers.tagInputDuplicate} />
        <small>{n.rules.clustersHint}</small>
      </div>
      <Field label={n.rules.receivers} hint={draft.receiverIds.length === 0 ? n.rules.noReceiversHint : undefined}>
        <div className="chips">
          {(receivers.data ?? []).map((r) => (
            <Chip key={r.id} on={draft.receiverIds.includes(r.id)} onClick={() => setDraft({ ...draft, receiverIds: toggle(draft.receiverIds, r.id) })}>{r.name}</Chip>
          ))}
        </div>
        {notFetched(receivers) && <LoadFailed query={receivers} line what={t.ui.states.notFetched.receivers} />}
      </Field>
      <div className="field">
        <span>{n.rules.timing}</span>
        <div className="pform">
          {RULE_TIMING_FIELDS.map((f) => (
            <Field key={f} label={n.rules[f] + fill(t.ui.join.paren, { text: n.seconds })}>
              <input className="input" inputMode="numeric" value={draft[f]} placeholder={n.rules.timingUseGlobal} onChange={(e) => setDraft({ ...draft, [f]: e.target.value })} />
            </Field>
          ))}
        </div>
        <small>{n.rules.timingHint}</small>
      </div>
      <Field label={n.rules.enabled}>
        <Seg label={n.rules.enabled} value={draft.enabled ? "on" : "off"} onChange={(v) => setDraft({ ...draft, enabled: v === "on" })} options={[{ value: "on", label: t.ui.common.enabled }, { value: "off", label: t.ui.common.disabled }]} />
      </Field>
      {touched && problemText.length > 0 && <Note tone="crit">{problemText.join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
