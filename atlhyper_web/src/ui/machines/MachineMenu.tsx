"use client";

/**
 * 管理一台机器：改收什么、换一枚令牌、平时会不会关机、吊销并拿掉。设置里的那张表与机器的详情页共用。
 * 「⋯」画在行里，弹窗由调用方画在表外面（表格里的字不换行，弹窗不能放在里面）。只给有 clusters.manage 的人，由调用方判断。
 */
import { useState, type ReactNode } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { Machine } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { REMOVE_COMMAND } from "@/lib/machine-command";
import { removeMachineMutation, rotateMachineTokenMutation, updateMachineMutation } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { CollectModal } from "./CollectModal";
import { InstallModal, type Issued } from "./InstallModal";

type Dialog = { kind: "rotate" | "revoke" | "collect"; machine: Machine } | { kind: "install"; issued: Issued };

/** menu：一台的「⋯」；dialogs：要画在别处的弹窗 */
export function useMachineMenu(clusterId: string, onRemoved?: () => void): { menu: (machine: Machine) => ReactNode; dialogs: ReactNode } {
  const { t } = useI18n();
  const s = t.ui.machines;
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);
  const failed = { onError: () => toast(s.failed) };
  const update = useMutation(updateMachineMutation());
  const rotate = useMutation(rotateMachineTokenMutation());
  const remove = useMutation(removeMachineMutation());
  const toggleOff = ({ id, name, sometimesOff }: Machine) =>
    update.mutate({ id, sometimesOff: !sometimesOff }, { onSuccess: () => toast(fill(sometimesOff ? s.marked.off : s.marked.on, { name })), ...failed });

  const menu = (machine: Machine) => {
    const label = fill(s.menu.open, { name: machine.name });
    const items = [
      { text: s.collect.menu, act: () => setDialog({ kind: "collect", machine }) },
      { text: s.menu.rotate, act: () => setDialog({ kind: "rotate", machine }) },
      { text: machine.sometimesOff ? s.menu.markOn : s.menu.markOff, act: () => toggleOff(machine) },
      { text: s.menu.revoke, act: () => setDialog({ kind: "revoke", machine }), danger: true },
    ];
    return (
      <PopoverButton
        className="btn sm ghost more"
        ariaLabel={label}
        title={label}
        content={(closeMenu, anchor) => (
          <Popover anchor={anchor} onClose={closeMenu} menu>
            {items.map((x) => (
              <button
                key={x.text}
                type="button"
                className={x.danger ? "danger" : undefined}
                onClick={() => {
                  closeMenu();
                  x.act();
                }}
              >
                {x.text}
              </button>
            ))}
          </Popover>
        )}
      >
        ⋯
      </PopoverButton>
    );
  };

  const name = dialog && "machine" in dialog ? dialog.machine.name : "";
  const dialogs = (
    <>
      {dialog?.kind === "rotate" && (
        <ConfirmModal
          title={fill(s.rotate.title, { name })}
          confirm={s.rotate.confirm}
          pending={rotate.isPending}
          onClose={close}
          onConfirm={() => rotate.mutate({ id: dialog.machine.id, deliver: (issued) => setDialog({ kind: "install", issued: { ...issued, clusterId } }) }, failed)}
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
            remove.mutate(dialog.machine.id, {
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
      {dialog?.kind === "collect" && <CollectModal machine={dialog.machine} clusterId={clusterId} onClose={close} />}
      {dialog?.kind === "install" && <InstallModal issued={dialog.issued} onClose={close} />}
    </>
  );
  return { menu, dialogs };
}
