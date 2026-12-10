"use client";

import { useEffect, useRef } from "react";
import { escapeStack } from "./escape-stack";

/**
 * 登记一层浮层：Esc 只在它是最上面一层时调 onEscape（不给 = 这一层挡住 Esc 但自己不关）。
 * onEscape 存在 ref 里：父组件每次渲染传新的箭头函数不会让浮层重新登记、重新抢焦点。
 */
export function useEscapeLayer(onEscape?: () => void) {
  const handler = useRef(onEscape);
  useEffect(() => {
    handler.current = onEscape;
  });
  useEffect(() => {
    const id = escapeStack.push();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || !escapeStack.isTop(id)) return;
      handler.current?.();
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      escapeStack.remove(id);
    };
  }, []);
}
