/** 「出了什么事」用的几张表，都来自语言文件 */
import { useI18n } from "@/i18n/context";
import type { WhatTexts } from "@/lib/incident/what";
import { reasonTextsOf } from "./reason-texts";

export function useWhatTexts(): WhatTexts {
  const { t } = useI18n();
  return { copy: t.ui.what, reasons: reasonTextsOf(t), signals: t.aiops.detail.signalName };
}
