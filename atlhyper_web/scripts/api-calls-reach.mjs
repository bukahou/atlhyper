/**
 * 页面用不用得到（api-calls.mjs 用）：从 src/app/ 下各文件的顶层语句出发，沿标识符引用走到的顶层语句都算用得到。
 * 只看引用关系，不看运行时条件（写在页面里但永远走不到的分支也算用得到）。
 */
import ts from "typescript";

/** 节点所在的顶层语句 */
export function topStatement(node) {
  let n = node;
  while (n.parent && !ts.isSourceFile(n.parent)) n = n.parent;
  return n;
}

/** 顶层语句的标识：「文件:起始行」 */
export function statementKey(rel, sf, stmt) {
  return `${rel}:${sf.getLineAndCharacterOfPosition(stmt.getStart(sf)).line + 1}`;
}

/**
 * @param {{ sf: ts.SourceFile, rel: string }[]} targets 算调用方的文件
 * @param {(node: ts.Node) => ts.Symbol | undefined} symbolOf 标识符 → 符号（已解开导入别名）
 * @returns {Set<string>} 用得到的顶层语句（statementKey）
 */
export function reachableStatements(targets, symbolOf) {
  const files = new Map(targets.map((t) => [t.sf, t.rel]));
  const refsOf = (stmt) => {
    const out = new Set();
    const visit = (n) => {
      if (ts.isIdentifier(n)) {
        for (const d of symbolOf(n)?.declarations ?? []) {
          if (files.has(d.getSourceFile())) out.add(topStatement(d));
        }
      }
      ts.forEachChild(n, visit);
    };
    visit(stmt);
    out.delete(stmt);
    return out;
  };

  const seen = new Set();
  const queue = [];
  for (const { sf, rel } of targets) {
    if (!rel.startsWith("src/app/")) continue;
    for (const stmt of sf.statements) if (!ts.isImportDeclaration(stmt)) queue.push(stmt);
  }
  while (queue.length > 0) {
    const stmt = queue.pop();
    if (seen.has(stmt)) continue;
    seen.add(stmt);
    for (const next of refsOf(stmt)) if (!seen.has(next)) queue.push(next);
  }
  return new Set([...seen].map((stmt) => statementKey(files.get(stmt.getSourceFile()), stmt.getSourceFile(), stmt)));
}
