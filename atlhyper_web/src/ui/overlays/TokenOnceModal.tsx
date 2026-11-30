"use client";

/**
 * 只显示一次的令牌（服务账号令牌、集群接入令牌）。
 * 明文只在调用方的本地状态里，关掉即丢弃；不进查询缓存、不进存储、不打日志。只能点底部按钮关。
 */
import { useState, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Modal } from "./Modal";

export function TokenOnceModal({ title, subject, token, usage, onClose }: { title: ReactNode; subject: ReactNode; token: string; usage: ReactNode; onClose: () => void }) {
  const { t } = useI18n();
  const u = t.ui.tokenOnce;
  const [copy, setCopy] = useState<"idle" | "copied" | "failed">("idle");
  return (
    <Modal sticky title={title} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{u.close}</Btn>}>
      <Note tone="crit" icon="alert">{u.warning}</Note>
      <p className="sm mut">{subject}</p>
      <div className="row">
        <code className="token grow">{token}</code>
        <Btn small icon={copy === "copied" ? "check" : "copy"} onClick={() => navigator.clipboard.writeText(token).then(() => setCopy("copied"), () => setCopy("failed"))}>
          {copy === "copied" ? t.ui.common.copied : t.ui.common.copy}
        </Btn>
      </div>
      {copy === "failed" && <small className="field-error">{u.copyFailed}</small>}
      <p className="sm mut">{usage}</p>
    </Modal>
  );
}
