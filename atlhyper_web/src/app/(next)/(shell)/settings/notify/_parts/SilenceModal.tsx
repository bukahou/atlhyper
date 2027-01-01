"use client";

/** 新建静默：只是不发通知，事件照常记录；到时间自动解除 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { createNotifySilenceMutation } from "@/queries/notify";
import { clusterListQuery } from "@/queries/session";
import { newSilenceDraft, silenceBodyFromDraft, silenceDraftProblems } from "@/lib/notify/notify-silence-input";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import { notFetched } from "@/lib/view-error";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function SilenceModal({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const n = t.notifications.silences;
  const [draft, setDraft] = useState(() => newSilenceDraft(new Date()));
  const [touched, setTouched] = useState(false);
  const clusters = useQuery(clusterListQuery());
  const create = useMutation(createNotifySilenceMutation());
  const problems = silenceDraftProblems(draft, new Date());
  const everything = draft.clusterId === "" && draft.namespace.trim() === "" && draft.subject.trim() === "";
  const submit = () => {
    setTouched(true);
    const body = silenceBodyFromDraft(draft);
    if (problems.length > 0 || !body) return;
    create.mutate(body, {
      onSuccess: () => {
        toast(n.createdToast);
        onClose();
      },
      onError: (e) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, t.notifications.errors, t.ui.join.paren)}`),
    });
  };
  return (
    <Modal title={n.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.notify.startSilence} pending={create.isPending} />}>
      <div className="pform">
        <Field label={n.cluster}>
          <select className="input" value={draft.clusterId} onChange={(e) => setDraft({ ...draft, clusterId: e.target.value })}>
            <option value="">{n.allClusters}</option>
            {(clusters.data ?? []).map((c) => <option key={c.clusterId} value={c.clusterId}>{c.clusterId}</option>)}
          </select>
          {notFetched(clusters) && <LoadFailed query={clusters} line what={t.ui.states.connection.clusterUnknown} />}
        </Field>
        <Field label={n.namespace}>
          <input className="input" value={draft.namespace} placeholder={n.namespacePlaceholder} onChange={(e) => setDraft({ ...draft, namespace: e.target.value })} />
        </Field>
      </div>
      <Field label={n.subject} hint={n.subjectHint}>
        <input className="input mono" value={draft.subject} placeholder={n.subjectPlaceholder} onChange={(e) => setDraft({ ...draft, subject: e.target.value })} />
      </Field>
      <div className="pform">
        <Field label={n.startsAt}>
          <input className="input" type="datetime-local" value={draft.startsAtLocal} onChange={(e) => setDraft({ ...draft, startsAtLocal: e.target.value })} />
        </Field>
        <Field label={n.endsAt}>
          <input className="input" type="datetime-local" value={draft.endsAtLocal} onChange={(e) => setDraft({ ...draft, endsAtLocal: e.target.value })} />
        </Field>
      </div>
      <Field label={n.comment} hint={t.ui.notify.commentHint}>
        <input className="input" value={draft.comment} placeholder={n.commentPlaceholder} onChange={(e) => setDraft({ ...draft, comment: e.target.value })} />
      </Field>
      <p className="sm mut">{n.heartbeatHint}</p>
      {everything && <Note tone="warn">{n.allAlertsWarning}</Note>}
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => n.problems[p]).join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
