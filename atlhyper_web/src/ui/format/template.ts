/**
 * 文案模板：「{name}」占位填参数（与现有文案的写法一致）。只做展示，不做业务计算。
 * 占位紧挨着汉字或假名、而填进去的值在那一头是英文或数字时，补一个空格（中日文与英文、数字之间留空格，
 * 与文案里其余地方的写法一致）；同一个占位的值有时是英文有时是中文（如 CPU / 堆内存），只能填的时候判断。
 */
const CJK = /[぀-ヿ㐀-䶿一-鿿]/;
const LATIN_OR_DIGIT = /[A-Za-z0-9]/;

export function fill(template: string, params: Record<string, string | number> = {}): string {
  return template.replace(/\{(\w+)\}/g, (whole: string, key: string, offset: number) => {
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
