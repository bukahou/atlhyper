"use client";

/** 横着排、窄屏能左右滚的一排（页签、分区导航）：选中的那个滚到看得见的地方。dep 变了（换了选中的、内容取到了）再滚一次 */
import { useEffect, useRef } from "react";

export function useSelectedInView<T extends HTMLElement>(dep: unknown) {
  const strip = useRef<T>(null);
  useEffect(() => {
    const box = strip.current?.getBoundingClientRect();
    const on = strip.current?.querySelector('.on, [aria-selected="true"]')?.getBoundingClientRect();
    if (strip.current && box && on) strip.current.scrollLeft += on.left - box.left - (box.width - on.width) / 2;
  }, [dep]);
  return strip;
}
