/**
 * 「数据旧了」（U3）要接到每一块：下面这些块的数据各来自一个信号，必须声明它（QueryBlock / ChartCard 的 signal，或 useSignalStale）。
 * 新加的块漏接时这里会报。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "../..");
const SHELL = path.join(SRC, "app", "(next)", "(shell)");

/** JSX 里某个组件带不带 signal 属性：返回 [带的个数, 不带的个数] */
export function signalAttrs(fileName: string, text: string, component: string): [number, number] {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  let withSignal = 0;
  let without = 0;
  const visit = (node: ts.Node) => {
    if ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) && node.tagName.getText(source) === component) {
      const has = node.attributes.properties.some((p) => ts.isJsxAttribute(p) && p.name.getText(source) === "signal");
      if (has) withSignal++;
      else without++;
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return [withSignal, without];
}

const read = (p: string) => readFileSync(p, "utf8");

describe("数据旧了接到各块", () => {
  it("守卫认得出带与不带 signal 的块", () => {
    expect(signalAttrs("x.tsx", `<><QueryBlock signal="k8s" query={q}>{() => null}</QueryBlock><ChartCard title="a" /></>`, "QueryBlock")).toEqual([1, 0]);
    expect(signalAttrs("x.tsx", `<ChartCard title="a" />`, "ChartCard")).toEqual([0, 1]);
  });

  it("总览：服务、受影响的服务、对外入口、节点四块与四个数（变更那块不属于某一个信号，最近出过的事在另一个文件）", () => {
    const f = path.join(SHELL, "_home", "HomeCards.tsx");
    expect(signalAttrs(f, read(f), "QueryBlock")).toEqual([4, 1]);
    expect(read(path.join(SHELL, "_home", "CalmHero.tsx"))).toContain("useSignalStale(");
  });

  it("日志柱图（总览与日志页共用）、错误列表与曲线", () => {
    const logs = path.join(SRC, "ui", "logs", "LogHistogram.tsx");
    expect(signalAttrs(logs, read(logs), "QueryBlock")).toEqual([1, 0]);
    const errors = path.join(SHELL, "errors", "page.tsx");
    expect(signalAttrs(errors, read(errors), "QueryBlock")).toEqual([1, 0]);
  });

  it("服务详情三张图、节点详情六张图", () => {
    const svc = path.join(SHELL, "services", "[ns]", "[name]", "_parts", "ServiceCharts.tsx");
    expect(signalAttrs(svc, read(svc), "ChartCard")[1]).toBe(0);
    const node = path.join(SHELL, "infra", "nodes", "[name]", "_parts", "NodeCharts.tsx");
    expect(signalAttrs(node, read(node), "ChartCard")[1]).toBe(0);
  });
});
