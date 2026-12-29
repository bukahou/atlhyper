"use client";

/**
 * 管理一台机器的「⋯」：换一枚令牌、平时会不会关机、吊销并拿掉，连同它们的弹窗。设置里的那张表与机器的详情页共用。
 * 只给有 clusters.manage 的人，由调用方判断。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { Machine } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { REMOVE_COMMAND } from "@/lib/machine-command";
import { removeMachineMutation, rotateMachineTokenMutation, updateMachineMutation } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { InstallModal, type Issued } from "./InstallModal";

type Dialog = { kind: "rotate" | "revoke" } | { kind: "install"; issued: Issued };

export function MachineMenu({ machine, clusterId, onRemoved }: { machine: Machine; clusterId: string; onRemoved?: () => void }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const name = machine.name;
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);
  const failed = { onError: () => toast(s.failed) };
  const update = useMutation(updateMachineMutation());
  const rotate = useMutation(rotateMachineTokenMutation());
  const remove = useMutation(removeMachineMutation());
  const toggleOff = () => {
    const sometimesOff = !machine.sometimesOff;
    update.mutate({ id: machine.id, sometimesOff }, { onSuccess: () => toast(fill(sometimesOff ? s.marked.on : s.marked.off, { name })), ...failed });
  };
  const label = fill(s.menu.open, { name });
  const item = (text: string, act: () => void, close: () => void, danger?: boolean) => (
    <button
      type="button"
      className={danger ? "danger" : undefined}
      onClick={() => {
        close();
        act();
      }}
    >
      {text}
    </button>
  );
  return (
    <>
      <PopoverButton
        className="btn sm ghost more"
        ariaLabel={label}
        title={label}
        content={(closeMenu, anchor) => (
          <Popover anchor={anchor} onClose={closeMenu} menu>
            {item(s.menu.rotate, () => setDialog({ kind: "rotate" }), closeMenu)}
            {item(machine.sometimesOff ? s.menu.markOn : s.menu.markOff, toggleOff, closeMenu)}
            {item(s.menu.revoke, () => setDialog({ kind: "revoke" }), closeMenu, true)}
          </Popover>
        )}
      >
        ⋯
      </PopoverButton>
      {dialog?.kind === "rotate" && (
        <ConfirmModal
          title={fill(s.rotate.title, { name })}
          confirm={s.rotate.confirm}
          pending={rotate.isPending}
          onClose={close}
          onConfirm={() => rotate.mutate({ id: machine.id, deliver: (issued) => setDialog({ kind: "install", issued: { ...issued, clusterId } }) }, failed)}
        >
          <p className="sm mut">{fill(s.rotate.body, { name })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "revoke" && (
        <ConfirmModal
          danger
          title={fill(s.revoke.title, { name })}
          confirm={s.revoke.confirm}
          pending={remove.isPending}
          onClose={close}
          onConfirm={() =>
            remove.mutate(machine.id, {
              onSuccess: () => {
                toast(fill(s.revoked, { name }));
                close();
                onRemoved?.();
              },
              ...failed,
            })
          }
        >
          <p className="sm mut">{s.revoke.body}</p>
          <CopyLine text={REMOVE_COMMAND} failed={s.install.copyFailed} />
        </ConfirmModal>
      )}
      {dialog?.kind === "install" && <InstallModal issued={dialog.issued} onClose={close} />}
    </>
  );
}
