/**
 * 文案模板：「{name}」占位填参数（与现有文案的写法一致）。只做展示，不做业务计算。
 * 占位紧挨着汉字或假名、而填进去的值在那一头是英文或数字时，补一个空格（中日文与英文、数字之间留空格，
 * 与文案里其余地方的写法一致）；同一个占位的值有时是英文有时是中文（如 CPU / 堆内存），只能填的时候判断。
 *
 * 单复数：「{n|Pod|Pods}」按参数 n 取一个词，值是 1 取前一个，其余（0、小数、「1.2K」）取后一个，数字本身另用 {n} 写。
 * 只有英文需要；中文、日文的文案不写这种占位，写法不受影响。
 */
const CJK = /[぀-ヿ㐀-䶿一-鿿]/;
const LATIN_OR_DIGIT = /[A-Za-z0-9]/;

const PLURAL = /\{(\w+)\|([^|{}]*)\|([^|{}]*)\}/g;

type Params = Record<string, string | number>;

/** 把「{n|单数|复数}」换成其中一个词；没给这个参数时原样保留 */
export function pickPlural(template: string, params: Params): string {
  return template.replace(PLURAL, (whole: string, key: string, one: string, other: string) =>
    key in params ? (String(params[key]) === "1" ? one : other) : whole,
  );
}

export function fill(template: string, params: Params = {}): string {
  return pickPlural(template, params).replace(/\{(\w+)\}/g, (whole: string, key: string, offset: number) => {
    if (!(key in params)) return whole;
    let value = String(params[key]);
    if (value === "") return value;
    const before = template[offset - 1];
    const after = template[offset + whole.length];
    if (before !== undefined && CJK.test(before) && LATIN_OR_DIGIT.test(value[0])) value = ` ${value}`;
    if (after !== undefined && CJK.test(after) && LATIN_OR_DIGIT.test(value[value.length - 1])) value = `${value} `;
    return value;
  });
}

/** 填「{n}」一个数（时长、每秒几次这类单位）：数与单位之间空不空由各语言的文案自己写好，这里不补空格 */
export function fillCount(template: string, n: string | number): string {
  return pickPlural(template, { n }).replace("{n}", String(n));
}

/** 单独成一格的短语首字母大写：同一个词在英文句子里小写（keeps crashing）、在状态格里大写；中文、日文不变 */
export const capitalized = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);
