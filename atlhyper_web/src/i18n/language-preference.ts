/**
 * 界面语言的偏好：用户手动选过就用选的，没选过按浏览器语言。
 * 这里不引语言文件：根布局出错时的那一页（app/global-error.tsx）也要用它
 */
import type { Language } from "@/types/common";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";

const STORAGE_KEY = "atlhyper-language";

/** 读不到偏好时（服务端渲染）用的语言 */
export const defaultLanguage: Language = "zh";

/** 语言开关上的顺序；名字各写各的 */
export const LANGUAGE_NAMES: Record<Language, string> = { zh: "中文", ja: "日本語", en: "English" };
export const LANGUAGES = Object.keys(LANGUAGE_NAMES) as Language[];

/** 写进 <html lang> 的值 */
export const HTML_LANG: Record<Language, string> = { zh: "zh-CN", ja: "ja", en: "en" };

/**
 * @param stored 存着的手动选择（没选过为 null）
 * @param browserLanguage 浏览器语言（如 "ja-JP"）；中文、日文之外的都用英文
 */
export function resolveLanguage(stored: string | null, browserLanguage: string): Language {
  const chosen = LANGUAGES.find((l) => l === stored);
  if (chosen) return chosen;
  const browser = browserLanguage.toLowerCase();
  if (browser.startsWith("zh")) return "zh";
  return browser.startsWith("ja") ? "ja" : "en";
}

function browserLanguage(): string {
  if (typeof navigator === "undefined") return "";
  return navigator.language || (navigator as unknown as { userLanguage?: string }).userLanguage || "";
}

export const languagePreferenceStore = createLocalPreferenceStore<Language>({
  storageKey: STORAGE_KEY,
  parse: (stored) => resolveLanguage(stored, browserLanguage()),
  // 服务端读不到浏览器语言，先按默认语言渲染（水合完成前页面本来也不显示）
  serverValue: defaultLanguage,
});
