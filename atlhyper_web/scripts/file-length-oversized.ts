/** 已经超过 300 行的源文件与它们的行数。只删不加、数只改小；要加或改大的，见 file-length.test.ts 里报错的说法 */
export const OVERSIZED: Record<string, number> = {
  "src/api/aiops.ts": 480,
  "src/i18n/locales/ja.ts": 493,
  "src/i18n/locales/notify-ja.ts": 301,
  "src/i18n/locales/ui-incidents-ja.ts": 584,
  "src/i18n/locales/ui-incidents-zh.ts": 610,
  "src/i18n/locales/ui-insight-ja.ts": 365,
  "src/i18n/locales/ui-insight-zh.ts": 369,
  "src/i18n/locales/ui-resources-ja.ts": 371,
  "src/i18n/locales/ui-resources-zh.ts": 382,
  "src/i18n/locales/zh.ts": 493,
  "src/types/i18n.ts": 556,
  "src/ui/styles/app.css": 384,
  "src/ui/styles/pages.css": 797,
};
