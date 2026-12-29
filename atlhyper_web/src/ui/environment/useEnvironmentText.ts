"use client";

/** 把后端给的代码与参数换成当前语言的一句话、一样东西的名字 */
import { useI18n } from "@/i18n/context";
import { environmentName, environmentText } from "@/lib/environment/text";
import type { EnvironmentKey, EnvironmentPhrase } from "@/types/environment";
import { useNow } from "@/ui/hooks/useNow";

export function useEnvironmentText() {
  const { t } = useI18n();
  const now = useNow(60_000);
  return {
    say: (phrase: EnvironmentPhrase) => environmentText(phrase, t.ui, now),
    nameOf: (key: EnvironmentKey, about: Record<string, unknown> = {}) => environmentName(key, about, t.ui, now),
  };
}
