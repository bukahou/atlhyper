"use client";

/** 机器上的一样东西（脚本、容器）的「⋯」：不再提醒、重新提醒。只给有 clusters.manage 的人，由调用方判断 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MachineItemQuietInput } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { quietMachineItemMutation } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";

/** item.quiet 是现在提不提醒 */
export function ItemMenu({ machineId, item }: { machineId: string; item: MachineItemQuietInput }) {
  const { t } = useI18n();
  const s = item.kind === "container" ? t.ui.machines.containers : t.ui.machines.scripts;
  const set = useMutation(quietMachineItemMutation());
  const label = fill(s.menu, { name: item.name });
  const toggle = () =>
    set.mutate(
      { id: machineId, item: { ...item, quiet: !item.quiet } },
      { onSuccess: () => toast(fill(item.quiet ? s.nowLoud : s.nowQuiet, { name: item.name })), onError: () => toast(t.ui.machines.failed) },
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
            {item.quiet ? s.turnLoud : s.turnQuiet}
          </button>
        </Popover>
      )}
    >
      ⋯
    </PopoverButton>
  );
}
