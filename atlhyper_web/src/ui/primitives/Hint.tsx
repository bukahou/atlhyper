"use client";

/** 「？」：这一块的数怎么来的、怎么算的。平时只有一个问号，点开写在它下面 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";

export function Hint({ children }: { children: ReactNode }) {
  const label = useI18n().t.ui.states.explain;
  return (
    <details className="hint">
      <summary aria-label={label} title={label}>?</summary>
      <div>{children}</div>
    </details>
  );
}
