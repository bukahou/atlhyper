"use client";

/**
 * 浮层（弹窗、抽屉、下拉、搜索面板）的焦点：打开时放进来，Tab 只在里面转，关掉后回到打开它的元素。
 * 几层叠着时只有最上面那层管 Tab。
 */
import { useEffect, type RefObject } from "react";
import { nextInLoop } from "./focus-loop";

const STOPS = "a[href],button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled),summary,[tabindex]:not([tabindex='-1'])";

const open: symbol[] = [];

interface Options {
  /** 打开时先停在哪；不给、找不到时停在浮层本身（要有 tabIndex -1） */
  first?: string;
  /** 浮层的位置算好、看得见之后才能放焦点 */
  ready?: boolean;
}

export function useFocusScope(box: RefObject<HTMLElement | null>, { first, ready = true }: Options = {}) {
  useEffect(() => {
    const el = box.current;
    if (!ready || !el) return;
    const opener = document.activeElement instanceof HTMLElement || document.activeElement instanceof SVGElement ? document.activeElement : null;
    const id = Symbol("focus scope");
    open.push(id);
    ((first && el.querySelector<HTMLElement>(first)) || el).focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Tab" || open[open.length - 1] !== id) return;
      const stops = [...el.querySelectorAll<HTMLElement>(STOPS)].filter((x) => x.checkVisibility());
      const active = document.activeElement as HTMLElement | null;
      const next = stops.length === 0 ? el : nextInLoop(stops, active, e.shiftKey);
      if (!next) return;
      e.preventDefault();
      next.focus();
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      open.splice(open.indexOf(id), 1);
      if (opener?.isConnected) opener.focus();
    };
  }, [box, first, ready]);
}
