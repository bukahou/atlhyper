"use client";

/**
 * 右侧抽屉：详情用。Esc 与点遮罩关闭，打开时把焦点放到关闭按钮上。
 */
import { useEffect, useRef, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Icon } from "@/ui/primitives/icons";

export function Drawer({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const { t } = useI18n();
  const closeBtn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    closeBtn.current?.focus();
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <>
      <div className="scrim" onClick={onClose} />
      <aside className="drawer" role="dialog" aria-modal="true" aria-label={label}>
        <button ref={closeBtn} className="icbtn x" type="button" aria-label={t.ui.common.close} onClick={onClose}>
          <Icon name="x" />
        </button>
        {children}
      </aside>
    </>
  );
}
