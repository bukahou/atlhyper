"use client";

/** 确认一个不可轻易撤回的操作（删除、提前结束等）：写明后果，危险的用红色按钮 */
import type { ReactNode } from "react";
import { Modal, ModalActions } from "./Modal";

export function ConfirmModal({ title, children, confirm, danger, pending, onConfirm, onClose }: { title: ReactNode; children: ReactNode; confirm: ReactNode; danger?: boolean; pending?: boolean; onConfirm: () => void; onClose: () => void }) {
  return (
    <Modal title={title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={onConfirm} confirm={confirm} danger={danger} pending={pending} />}>
      {children}
    </Modal>
  );
}
