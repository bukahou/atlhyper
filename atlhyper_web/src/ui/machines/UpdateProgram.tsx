"use client";

/** 把机器上的 Agent 换成主控带着的那一版：一台，或一个集群里能换的全部。点了先说清会怎样，再叫它换；进度在表里与详情里自己变 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { Machine } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { viewErrorCode } from "@/lib/view-error";
import { updateAllProgramsMutation, updateProgramMutation } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Btn } from "@/ui/primitives/basic";

/** 弹窗要画在表外面（表格里的字不换行）：button 画在行里，dialog 由调用方画在别处 */
export function useUpdateProgram(version: string) {
  const { t } = useI18n();
  const s = t.ui.machines.program;
  const [asked, setAsked] = useState<Machine | null>(null);
  const failed = useFailed();
  const update = useMutation(updateProgramMutation());
  const close = () => setAsked(null);
  const button = (machine: Machine) => (machine.program.canUpdate ? <Btn small onClick={() => setAsked(machine)}>{s.update}</Btn> : null);
  const dialog = asked && (
    <ConfirmModal
      title={fill(s.one.title, { name: asked.name, version })}
      confirm={s.one.confirm}
      pending={update.isPending}
      onClose={close}
      onConfirm={() => update.mutate(asked.id, { onSuccess: () => toast(fill(s.started, { name: asked.name })), onError: failed, onSettled: close })}
    >
      <p className="sm mut">{s.body}</p>
    </ConfirmModal>
  );
  return { button, dialog };
}

export function UpdateAllPrograms({ clusterId, count }: { clusterId: string; count: number }) {
  const { t } = useI18n();
  const s = t.ui.machines.program;
  const [open, setOpen] = useState(false);
  const failed = useFailed();
  const update = useMutation(updateAllProgramsMutation());
  const close = () => setOpen(false);
  return (
    <>
      <Btn small onClick={() => setOpen(true)}>{fill(s.updateAll, { n: count })}</Btn>
      {open && (
        <ConfirmModal
          title={fill(s.all.title, { n: count })}
          confirm={s.all.confirm}
          pending={update.isPending}
          onClose={close}
          onConfirm={() => update.mutate(clusterId, { onSuccess: ({ queued }) => toast(fill(s.startedAll, { n: queued })), onError: failed, onSettled: close })}
        >
          <p className="sm mut">{s.all.lead}</p>
          <p className="sm mut">{s.body}</p>
        </ConfirmModal>
      )}
    </>
  );
}

/** 点的时候已经换过、没有声音了：说清楚，别的只说没有做成 */
function useFailed() {
  const { t } = useI18n();
  return (error: unknown) => {
    toast(viewErrorCode(error) === "cannot_update" ? t.ui.states.viewErrors.cannot_update : t.ui.machines.failed);
  };
}
