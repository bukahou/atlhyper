"use client";

/**
 * 剖析那一句结论（后端给代码与参数）→ 当前语言的文字。剖析页签与抓剖析的方案共用。只做展示映射
 */
import type { components } from "@/types/api.gen";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";

type ProfileNote = components["schemas"]["ProfileNote"];

export function useProfileNoteText(): (note: ProfileNote | null | undefined) => string {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (note) => {
    if (!note) return "";
    const params: Record<string, string | number> = {};
    for (const [k, v] of Object.entries(note.params)) params[k] = typeof v === "number" ? v : String(v);
    return fill(p.notes[note.code] ?? note.code, params);
  };
}
