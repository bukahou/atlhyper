/**
 * 请求地址的解析（api-calls.mjs 用）：把 URL 参数的表达式追到它可能的取值，拼成接口路径。
 *
 * 取值表示成片段列表：字面文字 { t: "lit", v }，或解析不出的一段 { t: "wild", origin }（origin = 它来自哪个函数参数）。
 * 能追的：字符串与模板字面值、const 常量（含跨文件导入）、对象表的取值（obj.key / obj[key]）、
 * 返回路径的函数调用、+ 拼接、条件表达式、类型是字符串字面量联合的表达式（逐个展开）。
 */
import ts from "typescript";

/** 一个表达式最多展开成几种地址（对象表 × 字面量联合类型），超过的按解析不出处理 */
const MAX_PATTERNS = 64;

const lit = (v) => ({ t: "lit", v });
const wild = (origin) => ({ t: "wild", origin });

/** 去掉括号、as、satisfies、! 等不改变取值的外壳 */
export function unwrap(e) {
  while (
    ts.isParenthesizedExpression(e) ||
    ts.isAsExpression(e) ||
    ts.isSatisfiesExpression(e) ||
    ts.isNonNullExpression(e) ||
    ts.isTypeAssertionExpression(e)
  ) {
    e = e.expression;
  }
  return e;
}

/** 片段列表 → 接口路径；不含 /api/、或 /api/ 前面有字面文字（别的站点的地址）时为 null。查询串去掉，解析不出的写成 {} */
export function toPath(pieces) {
  let text = "";
  for (const p of pieces) text += p.t === "lit" ? p.v : "\u0000";
  const at = text.indexOf("/api/");
  if (at < 0 || text.slice(0, at).replaceAll("\u0000", "") !== "") return null;
  let rest = text.slice(at);
  const cut = rest.search(/[?#]/);
  if (cut >= 0) rest = rest.slice(0, cut);
  return rest.replace(/\u0000+/g, "{}");
}

/** 地址只是原样转交了外层函数 fn 的某个参数（前面最多拼了解析不出的后端地址）：返回那个参数的下标，否则 -1 */
export function forwardedParam(pieces, fn) {
  if (!fn) return -1;
  const params = pieces.filter((p) => p.t === "wild" && p.origin);
  const literalText = pieces
    .filter((p) => p.t === "lit")
    .map((p) => p.v)
    .join("");
  if (literalText !== "" || params.length !== 1) return -1;
  return fn.parameters.indexOf(params[0].origin);
}

/**
 * 绑定类型检查器的解析器。读到的字面值节点记进 consumed（之后不再当作「没落到调用上的路径」）。
 * @param {ts.TypeChecker} checker
 */
export function createUrlResolver(checker) {
  let consumed = new Set();

  const symbolOf = (node) => {
    let sym = checker.getSymbolAtLocation(node);
    if (sym && sym.flags & ts.SymbolFlags.Alias) sym = checker.getAliasedSymbol(sym);
    return sym;
  };

  const declOf = (node) => {
    const sym = symbolOf(node);
    return sym ? (sym.valueDeclaration ?? sym.declarations?.[0]) : undefined;
  };

  /** 函数类的声明（函数声明、赋给常量的箭头函数 / 函数表达式） */
  const functionOf = (decl) => {
    if (!decl) return undefined;
    if (ts.isFunctionDeclaration(decl) || ts.isArrowFunction(decl) || ts.isFunctionExpression(decl)) return decl;
    if (ts.isVariableDeclaration(decl) && decl.initializer) {
      const init = unwrap(decl.initializer);
      if (ts.isArrowFunction(init) || ts.isFunctionExpression(init)) return init;
    }
    return undefined;
  };

  /** 表达式的类型是字符串字面量（或它们的联合）时给出各个取值 */
  const literalValues = (expr) => {
    const type = checker.getTypeAtLocation(expr);
    const parts = type.isUnion() ? type.types : [type];
    if (parts.length > MAX_PATTERNS || !parts.every((p) => p.isStringLiteral())) return null;
    return parts.map((p) => [lit(p.value)]);
  };

  const product = (lists) => {
    let acc = [[]];
    for (const options of lists) {
      const next = [];
      for (const prefix of acc) for (const o of options) next.push([...prefix, ...o]);
      if (next.length > MAX_PATTERNS) return null;
      acc = next;
    }
    return acc;
  };

  const objectLiteralOf = (expr, seen) => {
    expr = unwrap(expr);
    if (ts.isObjectLiteralExpression(expr)) return expr;
    if (ts.isIdentifier(expr)) {
      const decl = declOf(expr);
      if (decl && ts.isVariableDeclaration(decl) && decl.initializer && !seen.has(decl)) {
        seen.add(decl);
        return objectLiteralOf(decl.initializer, seen);
      }
    }
    return undefined;
  };

  const returnedExpressions = (fn) => {
    if (!fn.body) return [];
    if (!ts.isBlock(fn.body)) return [fn.body];
    const out = [];
    const visit = (n) => {
      if (n !== fn.body && (ts.isFunctionLike(n) || ts.isClassLike(n))) return;
      if (ts.isReturnStatement(n) && n.expression) out.push(n.expression);
      ts.forEachChild(n, visit);
    };
    visit(fn.body);
    return out;
  };

  /** 多个来源的取值合起来；一个都没有或太多时为 null */
  const union = (lists) => {
    const out = lists.flat();
    return out.length > 0 && out.length <= MAX_PATTERNS ? out : null;
  };

  /** 表达式可能的取值（片段列表的列表）；解析不出返回 null */
  const resolveValue = (expr, seen) => {
    expr = unwrap(expr);
    if (ts.isStringLiteral(expr) || ts.isNoSubstitutionTemplateLiteral(expr)) {
      consumed.add(expr);
      return [[lit(expr.text)]];
    }
    if (ts.isTemplateExpression(expr)) {
      consumed.add(expr);
      const lists = [[[lit(expr.head.text)]]];
      for (const span of expr.templateSpans) {
        lists.push(resolvePiece(span.expression, seen));
        lists.push([[lit(span.literal.text)]]);
      }
      return product(lists);
    }
    if (ts.isBinaryExpression(expr) && expr.operatorToken.kind === ts.SyntaxKind.PlusToken) {
      return product([resolvePiece(expr.left, seen), resolvePiece(expr.right, seen)]);
    }
    if (ts.isConditionalExpression(expr)) {
      const a = resolveValue(expr.whenTrue, seen);
      const b = resolveValue(expr.whenFalse, seen);
      return a && b ? [...a, ...b] : (a ?? b);
    }
    if (ts.isIdentifier(expr)) {
      const decl = declOf(expr);
      const isConst = decl && ts.isVariableDeclaration(decl) && decl.initializer && ts.getCombinedNodeFlags(decl) & ts.NodeFlags.Const;
      if (isConst && !seen.has(decl)) {
        seen.add(decl);
        const v = resolveValue(decl.initializer, seen);
        seen.delete(decl);
        if (v) return v;
      }
      return literalValues(expr);
    }
    if (ts.isPropertyAccessExpression(expr)) {
      const obj = objectLiteralOf(expr.expression, new Set());
      const prop = obj?.properties.find((p) => ts.isPropertyAssignment(p) && p.name.getText() === expr.name.text);
      return (prop && resolveValue(prop.initializer, seen)) ?? literalValues(expr);
    }
    if (ts.isElementAccessExpression(expr)) {
      const obj = objectLiteralOf(expr.expression, new Set());
      const values = obj?.properties.filter(ts.isPropertyAssignment).map((p) => resolveValue(p.initializer, seen) ?? []);
      return (values && union(values)) ?? literalValues(expr);
    }
    if (ts.isCallExpression(expr)) {
      const fn = functionOf(declOf(expr.expression));
      if (fn && !seen.has(fn)) {
        seen.add(fn);
        const values = returnedExpressions(fn).map((r) => resolveValue(r, seen) ?? []);
        seen.delete(fn);
        const v = union(values);
        if (v) return v;
      }
      return literalValues(expr);
    }
    return literalValues(expr);
  };

  /** 模板或拼接里的一段：解析不出时是一个 {}，记下它是不是某个函数参数 */
  const resolvePiece = (expr, seen) => {
    const v = resolveValue(expr, seen);
    if (v) return v;
    const e = unwrap(expr);
    const decl = ts.isIdentifier(e) ? declOf(e) : undefined;
    return [[wild(decl && ts.isParameter(decl) ? decl : undefined)]];
  };

  return {
    symbolOf,
    declOf,
    functionOf,
    resolveValue: (expr) => resolveValue(expr, new Set()),
    /** 整个地址参数：解析不出时退成一个 {}（好认出原样转交参数的函数） */
    resolveArgument: (expr) => resolveValue(expr, new Set()) ?? resolvePiece(expr, new Set()),
    isConsumed: (node) => consumed.has(node),
    resetConsumed: () => {
      consumed = new Set();
    },
  };
}
