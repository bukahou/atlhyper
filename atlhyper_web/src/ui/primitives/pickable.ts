import type { KeyboardEvent } from "react";

/** 点一行就选中它的行（不是按钮元素）：键盘也能走到，回车、空格选中 */
export function pickable(pick: () => void, on: boolean) {
  return {
    role: "button",
    tabIndex: 0,
    "aria-pressed": on,
    onClick: pick,
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      pick();
    },
  } as const;
}
