import type { Language } from "@/types/common";
import type { Translations } from "@/types/i18n";
import { zh } from "./locales/zh";
import { ja } from "./locales/ja";
import { en } from "./locales/en";
import { defaultLanguage } from "./language-preference";

const translations: Record<Language, Translations> = {
  zh,
  ja,
  en,
};

export function getTranslations(lang: Language): Translations {
  return translations[lang] || translations[defaultLanguage];
}

export { zh, ja, en };
