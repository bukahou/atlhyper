"use client";

/**
 * 「问 AtlHyper」按钮：有 ai.chat 时去提问页，没有时显示带锁的按钮（按没登录 / 等级不够分别提示，⛔ 不把已登录的人带去登录页）。
 */
import type { ReactNode } from "react";
import { useCan } from "@/hooks/useCan";
import { Btn } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { paths } from "@/lib/paths";

export function AskButton({ children, onClick }: { children: ReactNode; onClick?: () => void }) {
  const can = useCan();
  if (!can("ai.chat")) return <LockedAction need="ai.chat">{children}</LockedAction>;
  return (
    <Btn small icon="spark" href={paths.ask()} onClick={onClick}>
      {children}
    </Btn>
  );
}
