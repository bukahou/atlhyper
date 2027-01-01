/** 颜色只有这几种意思：空 = 没有颜色，ok 好，warn 慢或要注意，crit 出错，acc 强调。部件按它取 ui/styles 里的颜色 */
export type Tone = "" | "ok" | "warn" | "crit" | "acc";
