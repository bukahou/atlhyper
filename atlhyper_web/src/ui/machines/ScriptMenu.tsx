"use client";

/** 一个脚本的「⋯」：不再提醒、重新提醒。只给有 clusters.manage 的人，由调用方判断 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MachineScript } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { quietMachineItemMutation } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";

export function ScriptMenu({ machineId, script: x }: { machineId: string; script: MachineScript }) {
  const { t } = useI18n();
  const s = t.ui.machines.scripts;
  const set = useMutation(quietMachineItemMutation());
  const label = fill(s.menu, { name: x.name });
  const toggle = () =>
    set.mutate(
      { id: machineId, item: { kind: x.kind, name: x.name, user: x.user, quiet: !x.quiet } },
      { onSuccess: () => toast(fill(x.quiet ? s.nowLoud : s.nowQuiet, { name: x.name })), onError: () => toast(t.ui.machines.failed) },
    );
  return (
    <PopoverButton
      className="btn sm ghost more"
      ariaLabel={label}
      title={label}
      content={(close, anchor) => (
        <Popover anchor={anchor} onClose={close} menu>
          <button
            type="button"
            onClick={() => {
              close();
              toggle();
            }}
          >
            {x.quiet ? s.turnLoud : s.turnQuiet}
          </button>
        </Popover>
      )}
    >
      ⋯
    </PopoverButton>
  );
}
