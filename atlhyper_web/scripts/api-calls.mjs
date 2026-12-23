/**
 * 列出前端实际调用的 Master 接口（方法 + 路径），输出 JSON，供 tools/apireconcile 与路由表、规格对账。
 *
 * 用法：node scripts/api-calls.mjs [前端目录，默认为本脚本的上一级]   → 标准输出 JSON
 *   { "calls": [{ "method", "path", "file", "line", "how", "reachable" }], "unresolved": [{ "file", "line", "text" }] }
 *   - path：路径里解析不出的部分（如 encodeURIComponent(id)）写成 {}，查询串去掉
 *   - method：GET / POST / PUT / DELETE / PATCH；说不准的为空串
 *   - how：call = 从发请求的调用解析出来；literal = 源码里的接口路径没有落到任何请求调用上（如拼给浏览器跳转的地址），方法未知
 *   - reachable：从 src/app/ 的页面沿引用走得到这处调用（见 api-calls-reach.mjs）
 *   - unresolved：认出是在发请求，但地址解析不出接口路径
 *
 * 前端没有类型化的请求客户端，地址散在 get/post/put/del(url) 的各种写法里（字面值、模板、常量、按种类取值的对象、
 * 返回路径的小函数、包了一层的 fetch），所以读 TypeScript 的语法树、用类型检查器追到值的定义（api-calls-url.mjs），⛔ 不用正则。
 * 发请求的入口只认这几个根：全局 fetch、axios 实例的 get/post/put/delete/patch、整页跳转的 location.assign / replace（按 GET）；
 * 把地址参数原样转交给它们的函数（request.ts 的 get/post/put/del、session.ts 的 postSession 等）自动认作同一种请求，
 * 调用它们的地方照样解析。
 *
 * 认不出的写法（会漏或说不准）：地址经函数参数从调用方传进来、又不是原样转交（如先拼上前缀再转交）；
 * 地址来自运行时数据（接口返回、用户输入）；一个解析不出的部分跨了多段路径；axios 实例以外的请求库；
 * 给 location.href 赋值、window.open、<a href> 这类跳转（只认 location.assign / replace）。
 */
import ts from "typescript";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { createUrlResolver, forwardedParam, toPath, unwrap } from "./api-calls-url.mjs";
import { reachableStatements, statementKey, topStatement } from "./api-calls-reach.mjs";

/** axios 实例的方法 → HTTP 方法 */
const AXIOS_METHODS = { get: "GET", post: "POST", put: "PUT", delete: "DELETE", patch: "PATCH" };

/** 整页跳转：浏览器按 GET 打开地址（如外部身份登录的发起地址） */
const NAVIGATION_METHODS = new Set(["assign", "replace"]);

/** 不算调用方的文件（相对前端目录）：每条写明原因 */
export const EXCLUDED_FILES = [
  { pattern: /^src\/types\/api\.gen\.ts$/, reason: "由规格生成的类型，列的是规格里的路径，不是调用" },
  { pattern: /\.test\.tsx?$/, reason: "测试" },
  { pattern: /^src\/mock\//, reason: "演示数据（审计记录里的路径等是数据）" },
  { pattern: /^src\/(app\/api\/|lib\/backend-proxy\.ts$)/, reason: "把页面的请求转给后端：地址是页面给的，不是另一处调用" },
  { pattern: /^src\/api\/web-version\.ts$/, reason: "问的是网页服务自己是哪一版（src/app/web-version），不是主控的接口" },
  { pattern: /\.d\.ts$/, reason: "类型声明" },
];

/**
 * 从 TypeScript 程序里列出接口调用。
 * @param {ts.Program} program
 * @param {(fileName: string) => string | null} relativeTarget 文件 → 相对前端目录的路径；不算调用方的返回 null
 */
export function extractApiCalls(program, relativeTarget) {
  const checker = program.getTypeChecker();
  const url = createUrlResolver(checker);
  const targets = [];
  for (const sf of program.getSourceFiles()) {
    const rel = relativeTarget(sf.fileName);
    if (rel !== null) targets.push({ sf, rel });
  }

  /** 原样转交地址的函数：函数节点 → { method, argIndex } */
  const wrappers = new Map();

  /** 这个调用是不是在发请求：{ method, urlArg, methodExpr? }；method 为 null 时从 methodExpr（fetch 的 init.method）解析 */
  const requestOf = (call) => {
    const callee = unwrap(call.expression);
    if (ts.isIdentifier(callee) && callee.text === "fetch") {
      const decl = url.declOf(callee);
      const isGlobal = !decl || decl.getSourceFile().isDeclarationFile || ts.getCombinedModifierFlags(decl) & ts.ModifierFlags.Ambient;
      if (isGlobal) {
        const init = call.arguments[1] && unwrap(call.arguments[1]);
        const methodProp = init && ts.isObjectLiteralExpression(init) ? init.properties.find((p) => ts.isPropertyAssignment(p) && p.name.getText() === "method") : undefined;
        return { method: methodProp ? null : "GET", urlArg: 0, methodExpr: methodProp?.initializer };
      }
    }
    if (ts.isPropertyAccessExpression(callee) && Object.hasOwn(AXIOS_METHODS, callee.name.text)) {
      const typeName = checker.typeToString(checker.getTypeAtLocation(callee.expression));
      if (typeName === "AxiosInstance" || typeName === "AxiosStatic") return { method: AXIOS_METHODS[callee.name.text], urlArg: 0 };
    }
    if (ts.isPropertyAccessExpression(callee) && NAVIGATION_METHODS.has(callee.name.text)) {
      if (checker.typeToString(checker.getTypeAtLocation(callee.expression)) === "Location") return { method: "GET", urlArg: 0 };
    }
    const w = wrappers.get(url.functionOf(url.declOf(callee)));
    return w ? { method: w.method, urlArg: w.argIndex } : null;
  };

  const methodsOf = (req) => {
    if (req.method !== null) return [req.method];
    const values = req.methodExpr ? url.resolveValue(req.methodExpr) : null;
    return values && values.every((p) => p.length === 1 && p[0].t === "lit") ? values.map((p) => p[0].v.toUpperCase()) : [""];
  };

  const enclosingFunction = (node) => {
    for (let n = node.parent; n; n = n.parent) {
      if (ts.isFunctionDeclaration(n) || ts.isArrowFunction(n) || ts.isFunctionExpression(n) || ts.isMethodDeclaration(n)) return n;
    }
    return undefined;
  };

  const lineOf = (sf, node) => sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1;

  /** 走一遍全部调用：record 为 null 时只认转交地址的函数，返回这一遍有没有认出新的 */
  const scan = (record) => {
    let found = false;
    for (const { sf, rel } of targets) {
      const visit = (node) => {
        const req = ts.isCallExpression(node) ? requestOf(node) : null;
        const urlExpr = req && node.arguments[req.urlArg];
        if (urlExpr) {
          const methods = methodsOf(req);
          const fn = enclosingFunction(node);
          let understood = false;
          for (const pieces of url.resolveArgument(urlExpr)) {
            const p = toPath(pieces);
            if (p !== null) {
              understood = true;
              const at = { file: rel, line: lineOf(sf, node), statement: statementKey(rel, sf, topStatement(node)) };
              for (const method of methods) record?.call({ method, path: p, how: "call", ...at });
              continue;
            }
            const idx = forwardedParam(pieces, fn);
            if (idx >= 0 && methods.length === 1) {
              understood = true;
              if (!wrappers.has(fn)) {
                wrappers.set(fn, { method: methods[0], argIndex: idx });
                found = true;
              }
            }
          }
          if (!understood) record?.unresolved({ file: rel, line: lineOf(sf, node), text: urlExpr.getText(sf).slice(0, 160) });
        }
        ts.forEachChild(node, visit);
      };
      visit(sf);
    }
    return found;
  };

  // 先一层层认全转交地址的函数，再正式记录
  for (let i = 0; i < 8 && scan(null); i++);
  url.resetConsumed();

  const calls = [];
  const unresolved = [];
  const seenCall = new Set();
  scan({
    call(c) {
      const key = `${c.method} ${c.path} ${c.file}:${c.line}`;
      if (!seenCall.has(key)) {
        seenCall.add(key);
        calls.push(c);
      }
    },
    unresolved: (u) => unresolved.push(u),
  });

  // 没落到任何请求调用上的接口路径（如拼给浏览器跳转的登录地址）：方法未知
  for (const { sf, rel } of targets) {
    const visit = (node) => {
      if (ts.isTypeNode(node) || ts.isImportDeclaration(node) || ts.isExportDeclaration(node) || url.isConsumed(node)) return;
      if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node) || ts.isTemplateExpression(node)) {
        for (const pieces of url.resolveValue(node) ?? []) {
          const p = toPath(pieces);
          if (p !== null) calls.push({ method: "", path: p, how: "literal", file: rel, line: lineOf(sf, node), statement: statementKey(rel, sf, topStatement(node)) });
        }
        return;
      }
      ts.forEachChild(node, visit);
    };
    visit(sf);
  }

  const reachable = reachableStatements(targets, url.symbolOf);
  const out = calls.map(({ statement, ...c }) => ({ ...c, reachable: reachable.has(statement) }));
  out.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method) || a.file.localeCompare(b.file) || a.line - b.line);
  return { calls: out, unresolved };
}

/** 相对前端目录的路径；只算 src/ 下、不在 EXCLUDED_FILES 里的 */
export function targetFilter(webDir) {
  return (fileName) => {
    const rel = path.relative(webDir, fileName).split(path.sep).join("/");
    if (!rel.startsWith("src/")) return null;
    if (EXCLUDED_FILES.some((x) => x.pattern.test(rel))) return null;
    return rel;
  };
}

/** 按前端目录的 tsconfig.json 建程序（路径别名 @/ 等照它解析） */
export function programForWebDir(webDir) {
  const configPath = path.join(webDir, "tsconfig.json");
  const parsed = ts.getParsedCommandLineOfConfigFile(
    configPath,
    { noEmit: true, incremental: false },
    {
      ...ts.sys,
      onUnRecoverableConfigFileDiagnostic: (d) => {
        throw new Error(ts.flattenDiagnosticMessageText(d.messageText, "\n"));
      },
    },
  );
  if (!parsed) throw new Error(`读不了 ${configPath}`);
  return ts.createProgram({ rootNames: parsed.fileNames, options: parsed.options });
}

const isMain = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  const webDir = path.resolve(process.argv[2] ?? path.join(path.dirname(fileURLToPath(import.meta.url)), ".."));
  const result = extractApiCalls(programForWebDir(webDir), targetFilter(webDir));
  process.stdout.write(JSON.stringify(result, null, 2) + "\n");
}
