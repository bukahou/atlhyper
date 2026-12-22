"use client";

/**
 * 右侧抽屉：详情用。Esc（只在它是最上面一层时）与点遮罩关闭。
 * 打开时焦点放到抽屉本身（只在打开时放一次），关掉后焦点回到打开它的元素。
 * 焦点不放在关闭按钮上：按住 Enter 打开时，键盘的自动重复会落在获得焦点的按钮上，把刚打开的抽屉关掉。
 */
import { useEffect, useRef, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Icon } from "@/ui/primitives/icons";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { useEscapeLayer } from "./useEscapeLayer";

export function Drawer({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const { t } = useI18n();
  const panel = useRef<HTMLElement>(null);
  useEscapeLayer(onClose);
  useEffect(() => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    panel.current?.focus();
    return () => {
      if (opener?.isConnected) opener.focus();
    };
  }, []);
  return (
    <>
      <div className="scrim" onClick={onClose} />
      <aside ref={panel} tabIndex={-1} className="drawer" role="dialog" aria-modal="true" aria-label={label}>
        <button className="icbtn x" type="button" aria-label={t.ui.common.close} title={t.ui.common.close} onClick={onClose}>
          <Icon name="x" />
        </button>
        <BlockBoundary>{children}</BlockBoundary>
      </aside>
    </>
  );
}
