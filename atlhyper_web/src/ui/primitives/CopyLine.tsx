"use client";

/** 一行要拿去别处用的文字（地址、命令、令牌）与复制按钮；复制不了时说一声，让人自己选中复制 */
import { useState } from "react";
import { useI18n } from "@/i18n/context";
import { Btn } from "./basic";

export function CopyLine({ text, failed }: { text: string; failed: string }) {
  const { t } = useI18n();
  const [copy, setCopy] = useState<"idle" | "copied" | "failed">("idle");
  return (
    <>
      <div className="row">
        <code className="token grow">{text}</code>
        <Btn small icon={copy === "copied" ? "check" : "copy"} onClick={() => navigator.clipboard.writeText(text).then(() => setCopy("copied"), () => setCopy("failed"))}>
          {copy === "copied" ? t.ui.common.copied : t.ui.common.copy}
        </Btn>
      </div>
      {copy === "failed" && <small className="field-error">{failed}</small>}
    </>
  );
}
