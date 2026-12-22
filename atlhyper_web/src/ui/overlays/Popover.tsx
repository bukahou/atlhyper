"use client";

/**
 * 顶栏与侧栏的下拉：贴着触发按钮出现，放不下时往上翻；点外面或 Esc 关闭，焦点回到触发按钮。
 * 下拉挂到 body 上（portal）：顶栏带 backdrop-filter，按规范它是 fixed 后代的包含块（Firefox 照此实现），
 * 留在顶栏里时按视口算的坐标会整体偏移一个侧栏宽。
 */
import { createPortal } from "react-dom";
import { useEscapeLayer } from "./useEscapeLayer";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useFocusScope } from "./useFocusScope";

/**
 * 一个触发按钮和它的下拉：自己管开关；按钮用回调 ref 把元素放进 state（渲染时不读 ref）。
 */
export function PopoverButton({
  className,
  ariaLabel,
  title,
  children,
  content,
}: {
  className: string;
  ariaLabel?: string;
  /** 悬停说明（只有图标时要给） */
  title?: string;
  children: ReactNode;
  content: (close: () => void, anchor: HTMLElement | null) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const close = useCallback(() => setOpen(false), []);
  return (
    <>
      <button ref={setAnchor} className={className} type="button" aria-label={ariaLabel} title={title} aria-expanded={open} onClick={() => setOpen((o) => !o)}>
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
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [anchor, onClose]);
  useEscapeLayer(onClose);
  useFocusScope(box, { ready: pos !== null });

  return createPortal(
    <div ref={box} className="pop" tabIndex={-1} role="dialog" style={pos ? { top: pos.top, left: pos.left } : { visibility: "hidden", top: 0, left: 0 }}>
      {children}
    </div>,
    document.body,
  );
}
