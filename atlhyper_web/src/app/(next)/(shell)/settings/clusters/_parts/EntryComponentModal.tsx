"use client";

/**
 * 声明一个入口路径上的组件：从后端给的工作负载里选（选了就填好三项），也可以直接填。
 * 种类的可选项与说明的上限由后端给；校验在后端，不合格时按后端给的字段与原因代码写成话。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { EntryPathView } from "@/api/entry-path";
import { useI18n } from "@/i18n/context";
import { fieldProblemOf } from "@/lib/field-problem";
import { declareEntryComponentMutation } from "@/queries/entry-path";
import { fill } from "@/lib/format/template";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function EntryComponentModal({ view, clusterId, onClose }: { view: EntryPathView; clusterId: string; onClose: () => void }) {
  const { t } = useI18n();
  const e = t.ui.clusters.entryPath;
  const declare = useMutation(declareEntryComponentMutation());
  const [picked, setPicked] = useState("");
  const [draft, setDraft] = useState<{ namespace: string; kind: string; name: string; note: string }>({ namespace: "", kind: view.options.kinds[0] ?? "", name: "", note: "" });
  const keyOf = (w: { namespace: string; kind: string; name: string }) => `${w.namespace}/${w.kind}/${w.name}`;
  const pick = (key: string) => {
    setPicked(key);
    const w = view.candidates.find((c) => keyOf(c) === key);
    if (w) setDraft({ ...draft, namespace: w.namespace, kind: w.kind, name: w.name });
  };
  const problem = fieldProblemOf(declare.error);
  const failure = !declare.error
    ? ""
    : problem && e.problems[problem.problem]
      ? fill(e.problems[problem.problem], { ...problem.params, field: e.fieldLabel[problem.field] ?? problem.field })
      : e.failed;
  return (
    <Modal
      title={e.modalTitle}
      onClose={onClose}
      footer={
        <ModalActions
          onCancel={onClose}
          confirm={e.add}
          pending={declare.isPending}
          disabled={draft.namespace.trim() === "" || draft.name.trim() === ""}
          onConfirm={() =>
            declare.mutate(
              { clusterId, input: { namespace: draft.namespace, kind: draft.kind, name: draft.name, note: draft.note } },
              {
                onSuccess: () => {
                  toast(e.added);
                  onClose();
                },
              },
            )
          }
        />
      }
    >
      <Field label={e.pick} hint={e.pickHint}>
        <select className="input" value={picked} onChange={(ev) => pick(ev.target.value)} aria-label={e.pick}>
          <option value="">{e.pickManual}</option>
          {view.candidates.map((w) => (
            <option key={keyOf(w)} value={keyOf(w)}>
              {`${w.namespace} / ${w.kind} / ${w.name}`}
            </option>
          ))}
        </select>
      </Field>
      <Field label={e.namespace}>
        <input className="input mono" value={draft.namespace} maxLength={63} onChange={(ev) => setDraft({ ...draft, namespace: ev.target.value })} aria-label={e.namespace} />
      </Field>
      <Field label={e.kind}>
        <select className="input" value={draft.kind} onChange={(ev) => setDraft({ ...draft, kind: ev.target.value })} aria-label={e.kind}>
          {view.options.kinds.map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </select>
      </Field>
      <Field label={e.name}>
        <input className="input mono" value={draft.name} maxLength={253} onChange={(ev) => setDraft({ ...draft, name: ev.target.value })} aria-label={e.name} />
      </Field>
      <Field label={e.note} hint={fill(e.noteHint, { max: view.options.noteMaxLength })}>
        <input className="input" value={draft.note} maxLength={view.options.noteMaxLength} onChange={(ev) => setDraft({ ...draft, note: ev.target.value })} aria-label={e.note} />
      </Field>
      {failure && <Note tone="crit">{failure}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
