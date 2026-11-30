"use client";

/**
 * 顶栏与侧栏的下拉：贴着触发按钮出现，放不下时往上翻；点外面或 Esc 关闭。
 */
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";

/**
 * 一个触发按钮和它的下拉：自己管开关；按钮用回调 ref 把元素放进 state（渲染时不读 ref）。
 */
export function PopoverButton({
  className,
  ariaLabel,
  children,
  content,
}: {
  className: string;
  ariaLabel?: string;
  children: ReactNode;
  content: (close: () => void, anchor: HTMLElement | null) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const close = useCallback(() => setOpen(false), []);
  return (
    <>
      <button ref={setAnchor} className={className} type="button" aria-label={ariaLabel} aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        {children}
      </button>
      {open && content(close, anchor)}
    </>
  );
}

export function Popover({ anchor, onClose, children }: { anchor: HTMLElement | null; onClose: () => void; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    const a = anchor?.getBoundingClientRect();
    const el = box.current;
    if (!a || !el) return;
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const up = a.bottom + 8 + h > window.innerHeight && a.top - 8 - h > 0;
    setPos({ top: up ? a.top - 8 - h : a.bottom + 8, left: Math.max(12, Math.min(window.innerWidth - w - 12, a.left)) });
  }, [anchor]);

  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (box.current?.contains(target) || anchor?.contains(target)) return;
      onClose();
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [anchor, onClose]);

  return (
    <div ref={box} className="pop" role="dialog" style={pos ? { top: pos.top, left: pos.left } : { visibility: "hidden", top: 0, left: 0 }}>
      {children}
    </div>
  );
}
