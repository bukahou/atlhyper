/** 平铺的文件超过 30 个的文件夹与为什么不拆。写「待拆」的是早晚要分开的 */
export const CROWDED: Record<string, string> = {
  "src/i18n/locales": "一页的文案一种语言一个文件",
  "src/api": "一类接口一个文件",
  "src/queries": "一类数据的查询一个文件",
  "src/lib": "待拆：登录、成员、通知、AI 设置的函数混着",
  "src/app/(next)/(shell)/incidents/[id]/_parts": "待拆：为什么、方案、复盘、影响几张卡混着",
};

/** 从 atlhyper_web 往下超过 4 层的文件夹与理由 */
export const DEEP: Record<string, string> = {};
