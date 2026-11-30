/**
 * 文案模板：「{name}」占位填参数（与现有文案的写法一致）。只做展示，不做业务计算。
 */
export function fill(template: string, params: Record<string, string | number> = {}): string {
  return template.replace(/\{(\w+)\}/g, (whole, key: string) => (key in params ? String(params[key]) : whole));
}
