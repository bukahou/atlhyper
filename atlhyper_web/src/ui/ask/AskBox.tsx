"use client";

/**
 * 提问框：一行输入 + 发送（回答输出中变成停止）。回车发送；输入法正在选字时不发。
 */
import { useState } from "react";
import { useI18n } from "@/i18n/context";
import { Icon } from "@/ui/primitives/icons";

export function AskBox({
  placeholder,
  initial = "",
  busy = false,
  disabled = false,
  onSend,
  onStop,
  className = "",
}: {
  placeholder: string;
  initial?: string;
  busy?: boolean;
  disabled?: boolean;
  onSend: (text: string) => void;
  onStop?: () => void;
  className?: string;
}) {
  const { t } = useI18n();
  const s = t.ui.ask;
  const [text, setText] = useState(initial);
  const send = () => {
    const q = text.trim();
    if (!q || busy || disabled) return;
    onSend(q);
    setText("");
  };
  return (
    <form
      className={`ask ${className}`}
      onSubmit={(e) => {
        e.preventDefault();
        send();
      }}
    >
      <label className={`ask-box${disabled ? " off" : ""}`}>
        <Icon name={disabled ? "lock" : "spark"} />
        <input
          type="text"
          value={text}
          disabled={disabled}
          placeholder={placeholder}
          aria-label={placeholder} // 外层的 label 里还有按钮：不写的话读屏把它念成「发送」
          autoComplete="off"
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && e.nativeEvent.isComposing) e.preventDefault();
          }}
        />
        {busy && onStop ? (
          <button type="button" aria-label={s.stop} title={s.stop} onClick={onStop}>
            <Icon name="x" />
          </button>
        ) : (
          <button type="submit" aria-label={s.send} title={s.send} disabled={disabled || !text.trim()}>
            <Icon name="up" />
          </button>
        )}
      </label>
    </form>
  );
}
