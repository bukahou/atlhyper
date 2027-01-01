"use client";

/**
 * 待核实的方案：写明为什么、要核实的是哪一条指令；「我核实过了」点开选实际生效了没有、写一句看到了什么（进审计与事件时间线，原结论不改）。
 * 能不能核实、那句话最多几个字由后端给；没有权限时上锁。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ActionPlan, PlanVerification } from "@/api/plans";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { verifyPlanMutation } from "@/queries/plans";
import { fill } from "@/lib/format/template";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn, Seg } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";
import { planFailureText } from "./failure-text";

/** 为什么待核实 */
export function VerifyWhy({ plan }: { plan: ActionPlan }) {
  const s = useI18n().t.ui.incidents.plans;
  return plan.needsVerification ? <p className="sm crit">{s.needsVerification[plan.needsVerification]}</p> : null;
}

export function VerifyAction({ plan }: { plan: ActionPlan }) {
  const s = useI18n().t.ui.incidents.plans;
  const can = useCan();
  const [open, setOpen] = useState(false);
  if (!plan.verifiable) return null;
  if (!can("cluster.operate")) return <LockedAction need="cluster.operate">{s.verify.open}</LockedAction>;
  return (
    <>
      <Btn small variant="primary" onClick={() => setOpen(true)}>
        {s.verify.open}
      </Btn>
      {open && <VerifyModal plan={plan} onClose={() => setOpen(false)} />}
    </>
  );
}

function VerifyModal({ plan, onClose }: { plan: ActionPlan; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans;
  const v = s.verify;
  const [outcome, setOutcome] = useState<PlanVerification["outcome"] | "">("");
  const [note, setNote] = useState("");
  const verify = useMutation(verifyPlanMutation());
  const about = plan.verifyAbout || "change";
  const submit = () => {
    if (!outcome) return;
    verify.mutate(
      { id: plan.id, body: { outcome, note: note.trim() } },
      {
        onSuccess: () => {
          toast(v.done);
          onClose();
        },
        onError: (e) => toast.error(planFailureText(e, s.errors, s.failed)),
      },
    );
  };
  return (
    <Modal title={v.title[about]} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={v.submit} pending={verify.isPending} disabled={!outcome || !note.trim()} />}>
      <VerifyWhy plan={plan} />
      <p>{v.how[about]}</p>
      <Seg
        label={v.title[about]}
        value={outcome}
        onChange={setOutcome}
        options={[
          { value: "effective", label: v.outcome.effective },
          { value: "not_effective", label: v.outcome.not_effective },
        ]}
      />
      <Field label={v.note} hint={fill(v.noteHint, { n: plan.verifyNoteMax })}>
        <textarea className="input" rows={3} maxLength={plan.verifyNoteMax} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <p className="mut2">{v.after}</p>
      <p className="mut2">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
