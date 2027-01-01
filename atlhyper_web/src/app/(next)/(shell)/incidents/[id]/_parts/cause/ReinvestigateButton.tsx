"use client";

/**
 * 补充说明后重新调查：卡底的按钮，点开在弹窗里写一句说明（字数上限由后端随调查结果下发），交给这一次调查。
 * 权限与审计与「开始调查」相同（ai.analyze，调用方已判过）。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { useReinvestigateNotes } from "@/store/reinvestigateNotes";
import { fill } from "@/lib/format/template";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";

/** 「这次没带上」多留一会儿：弹窗随着那一块换成「正在查」就没了，只剩这一句 */
const ALREADY_RUNNING_MS = 10_000;

/** initialNote：上一次没查完时带的补充说明（输入框先填上它，不用重写） */
export function ReinvestigateButton({ id, maxLength, initialNote }: { id: string; maxLength: number; initialNote?: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const [open, setOpen] = useState(false);
  const { notes, keep, drop } = useReinvestigateNotes();
  const note = notes[id] ?? initialNote ?? "";
  const start = useMutation(triggerAnalysisMutation(id));
  const length = [...note.trim()].length;
  return (
    <>
      <Btn small icon="spark" onClick={() => setOpen(true)}>
        {s.reinvestigate}
      </Btn>
      {open && (
        <Modal
          title={s.reinvestigateTitle}
          onClose={() => setOpen(false)}
          footer={
            <ModalActions
              onCancel={() => setOpen(false)}
              confirm={s.submit}
              pending={start.isPending}
              disabled={length === 0 || length > maxLength}
              onConfirm={() =>
                start.mutate(note.trim(), {
                  onSuccess: ({ alreadyRunning }) => {
                    if (alreadyRunning) {
                      toast.warning(t.ui.incidentPage.noteNotIncluded, { duration: ALREADY_RUNNING_MS });
                      return;
                    }
                    toast(s.submitted);
                    setOpen(false);
                    drop(id);
                  },
                  onError: () => toast.error(s.startFailed),
                })
              }
            />
          }
        >
          <p className="mut2">{s.reinvestigateHint}</p>
          <Field label={s.noteLabel}>
            <textarea className="input" rows={4} maxLength={maxLength} value={note} placeholder={s.notePlaceholder} onChange={(e) => keep(id, e.target.value)} aria-label={s.noteLabel} />
          </Field>
          <p className="xs mut2">{fill(s.noteCount, { n: length, max: maxLength })}</p>
        </Modal>
      )}
    </>
  );
}
