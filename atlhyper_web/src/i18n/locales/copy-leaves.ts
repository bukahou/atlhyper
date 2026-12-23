/** 文案树的核对工具（测试用）：列出每个字符串叶子，取出里面的占位 */
type Tree = { [key: string]: unknown };

/** 路径 → 文字；数组的下标也算一级 */
export function copyLeaves(tree: unknown, prefix = "", out = new Map<string, string>()): Map<string, string> {
  if (typeof tree === "string") {
    out.set(prefix, tree);
  } else if (tree && typeof tree === "object") {
    for (const [key, value] of Object.entries(tree as Tree)) copyLeaves(value, prefix ? `${prefix}.${key}` : key, out);
  }
  return out;
}

/** 一句里用到的参数名（「{n}」与「{n|Pod|Pods}」都算 n），去重排序 */
export function copyParams(text: string): string {
  return [...new Set([...text.matchAll(/\{(\w+)(?:\|[^{}]*)?\}/g)].map((m) => m[1]))].sort().join(",");
}
