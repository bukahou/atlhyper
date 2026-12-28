"use client";

/**
 * 只显示一次的令牌（服务账号令牌、集群接入令牌）。
 * 明文只在调用方的本地状态里，关掉即丢弃；不进查询缓存、不进存储、不打日志。只能点底部按钮关。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Btn } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Note } from "@/ui/primitives/layout";
import { Modal } from "./Modal";

export function TokenOnceModal({ title, subject, token, usage, onClose }: { title: ReactNode; subject: ReactNode; token: string; usage: ReactNode; onClose: () => void }) {
  const { t } = useI18n();
  const u = t.ui.tokenOnce;
  return (
    <Modal sticky title={title} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{u.close}</Btn>}>
      <Note tone="crit" icon="alert">{u.warning}</Note>
      <p className="sm mut">{subject}</p>
      <CopyLine text={token} failed={u.copyFailed} />
      <p className="sm mut">{usage}</p>
    </Modal>
  );
}
