"use client";

/**
 * 弹窗：标题、正文、底部按钮。Esc 与点遮罩关闭；打开时焦点放在第一个输入框或按钮上，关掉后回到打开它的元素。
 * sticky：只能用底部按钮关（一关就再也看不到的内容，比如只显示一次的令牌）。
 * 写操作的弹窗都要写明「会发生什么」和「会记进审计」（规范页「每一页的骨架」）。
 */
import { useId, useRef, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Icon } from "@/ui/primitives/icons";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { useEscapeLayer } from "./useEscapeLayer";
import { useFocusScope } from "./useFocusScope";

export function Modal({ title, onClose, children, footer, wide, sticky }: { title: ReactNode; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean; sticky?: boolean }) {
  const { t } = useI18n();
  const box = useRef<HTMLDivElement>(null);
  const titleId = useId();
  useEscapeLayer(sticky ? undefined : onClose);
  useFocusScope(box, { first: "input:not(:disabled),select:not(:disabled),textarea:not(:disabled),button:not(.icbtn):not(:disabled)" });
  return (
    <>
      <div className="scrim" onClick={sticky ? undefined : onClose} />
      <div className="modal" tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby={titleId} ref={box} style={wide ? { width: "min(640px, calc(100vw - 32px))" } : undefined}>
        <header>
          <h2 id={titleId}>{title}</h2>
          {!sticky && (
            <button className="icbtn" type="button" aria-label={t.ui.common.close} title={t.ui.common.close} onClick={onClose}>
              <Icon name="x" />
            </button>
          )}
        </header>
        <div className="modal-bd"><BlockBoundary>{children}</BlockBoundary></div>
        {footer && <footer>{footer}</footer>}
      </div>
    </>
  );
}

/** 弹窗底部的「取消 + 确定」；pending 时确定按钮显示进行中并禁用 */
export function ModalActions({ onCancel, onConfirm, confirm, danger, pending, disabled }: { onCancel: () => void; onConfirm: () => void; confirm: ReactNode; danger?: boolean; pending?: boolean; disabled?: boolean }) {
  const { t } = useI18n();
  return (
    <>
      <button type="button" className="btn" onClick={onCancel}>{t.ui.common.cancel}</button>
      <button type="button" className={`btn ${danger ? "danger" : "primary"}`} onClick={onConfirm} disabled={pending || disabled}>
        {pending ? t.ui.common.working : confirm}
      </button>
    </>
  );
}
