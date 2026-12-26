"use client";

/**
 * 被省略号截掉的文字，指针移上去时补上悬停提示（全文）。表格的格子、卡片标题都靠样式截断，
 * 截没截要看实际宽度，所以在移上去那一刻量，不在每个用到的地方各写一遍 title。
 */
import { useEffect } from "react";

/** 从指针所在的元素往外看几层：格子里常再包一两层 */
const LEVELS = 4;

function isTruncated(el: HTMLElement): boolean {
  const style = getComputedStyle(el);
  if (style.textOverflow !== "ellipsis" && style.webkitLineClamp === "none") return false;
  return el.scrollWidth > el.clientWidth || (style.webkitLineClamp !== "none" && el.scrollHeight > el.clientHeight);
}

export function useFullTextOnHover() {
  useEffect(() => {
    const added = new WeakSet<HTMLElement>();
    const onOver = (e: PointerEvent) => {
      let el = e.target instanceof Element ? e.target.closest<HTMLElement>("*:not(svg *, svg)") : null;
      for (let i = 0; el && i < LEVELS; i++, el = el.parentElement) {
        // 页面自己写了说明的不动；以前补上的每次重量（内容、宽度会变）
        if (el.title && !added.has(el)) return;
        if (isTruncated(el)) {
          el.title = el.innerText.replace(/\s+/g, " ").trim();
          added.add(el);
          return;
        }
        if (added.has(el)) el.removeAttribute("title");
      }
    };
    document.addEventListener("pointerover", onOver);
    return () => document.removeEventListener("pointerover", onOver);
  }, []);
}
