/** 页面上的字：有没有露出代码、占位符，日文、英文界面里有没有漏翻的中文 */
import { LANGUAGE_NAMES } from "@/i18n/language-preference";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";
import { codesInSpec } from "./spec";

/** 语言文件里的全部文字（带占位的按占位切开，只取两边的字） */
function wordsIn(node: unknown, out = new Set<string>()): Set<string> {
  if (typeof node === "string") for (const part of node.split(/\{[^}]*\}/)) out.add(part.trim());
  else if (typeof node === "object" && node !== null) for (const v of Object.values(node)) wordsIn(v, out);
  return out;
}

const HAN = /\p{Script=Han}/u;
const japanese = wordsIn(ja);
const japaneseHan = new Set([...japanese].flatMap((s) => [...s]).filter((c) => HAN.test(c)));
const chineseOnlyHan = new Set([...wordsIn(zh)].flatMap((s) => [...s]).filter((c) => HAN.test(c) && !japaneseHan.has(c)));
const chineseOnly = new Set([...wordsIn(zh)].filter((s) => HAN.test(s) && !japanese.has(s)));

/** 只在中文文案里出现的字，或整句就是中文文案 */
export function leftoverChinese(texts: string[]): string[] {
  return [...new Set(texts)].filter((text) => chineseOnly.has(text) || [...text].some((c) => chineseOnlyHan.has(c)));
}

const CJK_RUN = /[　-ヿ㐀-䶿一-鿿＀-￯]+/gu;
const nativeNames = new Set(Object.values(LANGUAGE_NAMES));

/** 英文界面里的中文、日文字与标点；数据本来就有的（sent 是假后端回过的内容）与语言自己的名字不算 */
export function leftoverCjk(texts: string[], sent: string): string[] {
  return [...new Set(texts)].filter((text) => !nativeNames.has(text) && (text.match(CJK_RUN) ?? []).some((run) => !sent.includes(run)));
}

/** 英文两句话连在一起、中间没空格的（「…for it.These are…」）；innerText 是整页的 innerText */
export function gluedSentences(innerText: string, sent: string): string[] {
  const found = innerText.match(/\S*[\p{L}\p{N})%”][.!?;,:][\p{Lu}“(]\S*/gu) ?? [];
  // 数据里的代码、报错（context.DeadlineExceeded、被截断的函数名）不算；sent 是 JSON 原文，引号带反斜杠
  return [...new Set(found)].filter((x) => !sent.includes(JSON.stringify(x.replace(/[:;,.…]+$/, "")).slice(1, -1)));
}

// 路由模板里的 /orders/{orderId} 不算；说明文字里有一处本来就写着 {id}（「路径里的编号折成 {id}」），也不算
const PLACEHOLDER = /(?<!\/)\{(?!id\})[a-zA-Z][a-zA-Z0-9_]*\}|\bundefined\b|\bNaN\b|\[object |Invalid Date/;
const codes = codesInSpec();
/** 英文文案里小写的一个词可能正好与某个代码同形（如 running） */
const english = wordsIn(en);

/** 整段文字就是一个代码（规格里枚举的取值，如 rate_limited、slo.none），或还留着没填的占位；inEnglish 时英文文案里有的词不算代码 */
export function leakedCodes(texts: string[], { inEnglish = false } = {}): string[] {
  return [...new Set(texts)].filter((text) => PLACEHOLDER.test(text) || (codes.has(text) && !(inEnglish && english.has(text))));
}

/** 带占位的一句文案 → 能对上任何取值的样式 */
export function sentence(template: string): RegExp {
  return new RegExp(template.split(/\{[^}]*\}/).map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(".+"));
}
