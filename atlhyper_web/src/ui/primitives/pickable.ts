import type { KeyboardEvent } from "react";

/**
 * 点一行就选中它的行（不是按钮元素）：键盘也能走到，回车、空格选中。
 * 行里另有链接的不能当按钮（按钮里不许再有能点的）：给 label，当成一组。
 */
export function pickable(pick: () => void, on: boolean, label?: string) {
  return {
    ...(label === undefined ? { role: "button", "aria-pressed": on } : { role: "group", "aria-label": label, "aria-current": on }),
    tabIndex: 0,
    onClick: pick,
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      pick();
    },
  };
}
