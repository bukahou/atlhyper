"use client";

/**
 * 新建 / 修改告警条件。能看的指标、持续多久、严重度的可选项都来自列表接口（业务参数由后端给）；
 * 合不合格由后端判，不合格时提示检查。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { AlertCondition, ConditionInput, ConditionMetric, ConditionTarget } from "@/api/conditions";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { conditionsQuery, saveConditionMutation } from "@/queries/conditions";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { toConditionInput } from "./condition-input";
import { ConditionPreviewLine } from "./ConditionPreviewLine";
import { ErrorGroupPicker } from "./ErrorGroupPicker";
import { ServiceTargetFields } from "./ServiceTargetFields";

type Kind = ConditionTarget["kind"];
const KINDS: Kind[] = ["service", "pod", "node", "pvc", "host", "error_group"];
/** 不带命名空间的对象 */
const CLUSTER_WIDE: Kind[] = ["node", "host", "error_group"];

export function ConditionModal({ editing, onClose }: { editing: AlertCondition | null; onClose: () => void }) {
  const { t } = useI18n();
  const c = t.ui.notify.cond;
  const m = c.modal;
  const { clusterId } = useCurrentCluster();
  const list = useQuery(conditionsQuery(clusterId, true)).data;
  const options = list?.options;
  const save = useMutation(saveConditionMutation());
  const [draft, setDraft] = useState<ConditionInput>(
    editing
      ? toConditionInput(editing)
      : { clusterId, name: "", source: "metric", target: { kind: "service", namespace: "", name: "" }, metric: "service.error_rate", op: "gt", threshold: 5, forSeconds: 300, severity: "high", enabled: true },
  );
  const [thresholdText, setThresholdText] = useState(String(draft.threshold));
  const metrics = options?.metrics ?? [];
  const unit = metrics.find((x) => x.key === draft.metric)?.unit;
  const set = (patch: Partial<ConditionInput>) => setDraft({ ...draft, ...patch });
  const setTarget = (patch: Partial<ConditionTarget>) => set({ target: { ...draft.target, ...patch } });
  const pickKind = (kind: Kind) => {
    const first = metrics.find((x) => x.targetKind === kind);
    set({
      target: { kind, namespace: CLUSTER_WIDE.includes(kind) ? "" : draft.target.namespace, name: "" },
      metric: first?.key ?? draft.metric,
      source: first?.source ?? draft.source,
    });
  };
  const pickMetric = (key: ConditionMetric) => set({ metric: key, source: metrics.find((x) => x.key === key)?.source ?? draft.source });

  const submit = () =>
    save.mutate(
      { id: editing?.id ?? null, input: { ...draft, threshold: Number(thresholdText) } },
      {
        onSuccess: () => {
          toast(editing ? m.savedToast : draft.enabled ? m.createdToast : m.createdDisabledToast);
          onClose();
        },
        onError: (e) => toast.error(isAxiosError(e) && e.response?.status === 400 ? m.invalid : m.failed),
      },
    );

  const kind = draft.target.kind;
  return (
    <Modal wide title={editing ? m.editTitle : m.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} disabled={!options} />}>
      <Field label={m.name}>
        <input className="input" value={draft.name} maxLength={60} placeholder={m.namePlaceholder} onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <div className="pform">
        <Field label={m.kind}>
          <select className="input" value={kind} onChange={(e) => pickKind(e.target.value as Kind)} disabled={!!editing}>
            {KINDS.map((k) => <option key={k} value={k}>{c.kinds[k]}</option>)}
          </select>
        </Field>
        <Field label={m.metric}>
          <select className="input" value={draft.metric} onChange={(e) => pickMetric(e.target.value as ConditionMetric)}>
            {metrics.filter((x) => x.targetKind === kind).map((x) => <option key={x.key} value={x.key}>{c.metrics[x.key] ?? x.key}</option>)}
          </select>
        </Field>
      </div>
      {kind === "service" ? (
        <div className="pform">
          <ServiceTargetFields services={list?.services ?? []} namespace={draft.target.namespace} name={draft.target.name} onChange={setTarget} />
        </div>
      ) : (
      <div className="pform">
        {!CLUSTER_WIDE.includes(kind) && (
          <Field label={m.namespace}>
            <input className="input mono" value={draft.target.namespace} onChange={(e) => setTarget({ namespace: e.target.value.trim() })} />
          </Field>
        )}
        <Field
          label={{ service: m.serviceName, pod: m.workload, node: m.nodeName, pvc: m.pvc, host: m.host, error_group: m.errorGroup }[kind]}
          hint={{ service: undefined, pod: m.workloadHint, node: m.nodeHint, pvc: m.pvcHint, host: m.hostHint, error_group: m.errorGroupHint }[kind]}
        >
          {kind === "error_group" ? (
            <ErrorGroupPicker value={draft.target.name} onChange={(name) => setTarget({ name })} />
          ) : (
            <input className="input mono" value={draft.target.name} onChange={(e) => setTarget({ name: e.target.value.trim() })} />
          )}
        </Field>
      </div>
      )}
      <div className="pform three">
        <Field label={m.op}>
          <select className="input" value={draft.op} onChange={(e) => set({ op: e.target.value as ConditionInput["op"] })}>
            <option value="gt">{c.ops.gt}</option>
            <option value="lt">{c.ops.lt}</option>
          </select>
        </Field>
        <Field label={m.threshold} hint={unit ? c.units[unit].trim() : undefined}>
          <input className="input num" inputMode="decimal" value={thresholdText} onChange={(e) => setThresholdText(e.target.value)} />
        </Field>
        <Field label={m.forSeconds} hint={m.forHint}>
          <select className="input" value={draft.forSeconds} onChange={(e) => set({ forSeconds: Number(e.target.value) })}>
            {(options?.forSeconds ?? [draft.forSeconds]).map((s) => <option key={s} value={s}>{s === 0 ? c.immediately : spanText(s, t.ui.notify.duration)}</option>)}
          </select>
        </Field>
      </div>
      <div className="pform">
        <Field label={m.severity}>
          <select className="input" value={draft.severity} onChange={(e) => set({ severity: e.target.value as ConditionInput["severity"] })}>
            {(options?.severities ?? [draft.severity]).map((s) => <option key={s} value={s}>{t.ui.incidents.severity[s] ?? s}</option>)}
          </select>
        </Field>
        <label className="row field">
          <input type="checkbox" checked={draft.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
          <span>{m.enabled}</span>
        </label>
      </div>
      <ConditionPreviewLine input={{ ...draft, threshold: Number(thresholdText) }} />
      {editing?.overlap && (
        <Note>{fill(m.overlap, { name: c.builtin.names[editing.overlap.detector], state: editing.overlap.enabled ? m.overlapState.on : m.overlapState.off })}</Note>
      )}
      <Note>{m.note}</Note>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
