"use client";

/**
 * 长列表先列前几项，底下一行「另外 N 个」，点开列全（顺序由后端排好）。只多出一个时直接列出来，不另占一行。
 */
import { useState, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";

export function useFirstRows<T>(rows: T[], limit: number): { shown: T[]; more: ReactNode } {
  const { t } = useI18n();
  const [all, setAll] = useState(false);
  const rest = rows.length - limit;
  if (rest <= 1) return { shown: rows, more: null };
  return {
    shown: all ? rows : rows.slice(0, limit),
    more: (
      <button type="button" className="more-rows" aria-expanded={all} onClick={() => setAll((v) => !v)}>
        {all ? t.ui.states.fewerRows : fill(t.ui.states.moreRows, { n: rest })}
      </button>
    ),
  };
}
