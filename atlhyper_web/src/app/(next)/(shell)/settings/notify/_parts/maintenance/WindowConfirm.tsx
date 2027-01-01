"use client";

/** 停用、启用、删除一条维护时段前的确认：写明之后会怎样；已经按计划内记下的事件不变 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MaintenanceWindow } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { maintenanceFailureText } from "@/lib/maintenance/failure";
import { requestFromWindow } from "@/lib/maintenance/window-form";
import { deleteMaintenanceWindowMutation, saveMaintenanceWindowMutation } from "@/queries/maintenance";
import { fill } from "@/lib/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";

export function WindowConfirm({ action, target, onClose }: { action: "disable" | "enable" | "delete"; target: MaintenanceWindow; onClose: () => void }) {
  const { t } = useI18n();
  const copy = t.ui.maintenance.confirm[action];
  const save = useMutation(saveMaintenanceWindowMutation());
  const remove = useMutation(deleteMaintenanceWindowMutation());
  const done = {
    onSuccess: () => {
      toast(copy.toast);
      onClose();
    },
    onError: (e: unknown) => toast(`${t.ui.common.failedPrefix}${maintenanceFailureText(e, t.ui.maintenance.failures, t.notifications.errors, t.ui.join.paren)}`),
  };
  const confirm = () => {
    if (action === "delete") remove.mutate(target.id, done);
    else save.mutate({ id: target.id, input: requestFromWindow(target, action === "enable") }, done);
  };
  return (
    <ConfirmModal title={fill(copy.title, { name: target.name })} confirm={copy.confirm} danger={action === "delete"} pending={save.isPending || remove.isPending} onClose={onClose} onConfirm={confirm}>
      <p className="sm">{copy.body}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </ConfirmModal>
  );
}
