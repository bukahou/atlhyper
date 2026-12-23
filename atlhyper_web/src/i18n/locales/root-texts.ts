/**
 * 根布局用的几句字：网页描述，与根布局本身抛错时那一页。
 * 那一页拿不到语言的 Provider、也不该再依赖完整的语言文件，所以单独一份、三种语言放在一起。
 */
import type { Language } from "@/types/common";

export const ROOT_TEXTS: Record<Language, { description: string; crashed: string; retry: string }> = {
  zh: { description: "AtlHyper：从现象一环一环追到源头的监控平台", crashed: "页面出错了", retry: "重试" },
  ja: { description: "AtlHyper：症状から一段ずつ発生源までたどる監視プラットフォーム", crashed: "ページでエラーが発生しました", retry: "再試行" },
  en: { description: "AtlHyper: monitoring that follows a symptom back to its source, one link at a time", crashed: "Something went wrong on this page", retry: "Try again" },
};
