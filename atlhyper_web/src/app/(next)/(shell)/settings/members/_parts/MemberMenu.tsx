"use client";

/** 一行右边的「⋯」：能做的几件，照后端给的 actions 列，次序固定；自己那一行指到「我的账号」 */
import type { MemberAction, MemberListItem } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";

const MENU = ["setup_code", "change_email", "reregister", "end_logins", "unlock", "delete"] as const satisfies readonly MemberAction[];
export type MenuAction = (typeof MENU)[number];

export function MemberMenu({ member, name, self, onAction }: { member: MemberListItem; name: string; self: boolean; onAction: (action: MenuAction) => void }) {
  const { t } = useI18n();
  const m = t.ui.members.menu;
  const label = fill(m.open, { name });
  return (
    <PopoverButton
      className="btn sm ghost more"
      ariaLabel={label}
      title={label}
      content={(close, anchor) => (
        <Popover anchor={anchor} onClose={close} menu>
          {MENU.filter((action) => member.actions.includes(action)).map((action) => (
            <button
              key={action}
              type="button"
              className={action === "delete" ? "danger" : undefined}
              onClick={() => {
                close();
                onAction(action);
              }}
            >
              {m[action]}
            </button>
          ))}
          {self ? <UiLink href={paths.account()} onClick={close}>{m.self}</UiLink> : !member.actions.includes("change_email") && <p>{m.adminEmail}</p>}
        </Popover>
      )}
    >
      ⋯
    </PopoverButton>
  );
}
