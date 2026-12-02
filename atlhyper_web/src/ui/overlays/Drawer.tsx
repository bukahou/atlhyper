"use client";

/**
 * 右侧抽屉：详情用。Esc（只在它是最上面一层时）与点遮罩关闭；打开时把焦点放到关闭按钮上（只在打开时放一次）。
 */
import { useEffect, useRef, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Icon } from "@/ui/primitives/icons";
import { useEscapeLayer } from "./useEscapeLayer";

export function Drawer({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const { t } = useI18n();
  const closeBtn = useRef<HTMLButtonElement>(null);
  useEscapeLayer(onClose);
  useEffect(() => {
    closeBtn.current?.focus();
  }, []);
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
