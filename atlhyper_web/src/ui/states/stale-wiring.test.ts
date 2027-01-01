/**
 * 「数据旧了」（U3）要接到每一块：下面这些块的数据各来自一个信号，必须声明它（QueryBlock / StaleMark 的 signal，或 useSignalStale）。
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
    expect(signalAttrs("x.tsx", `<><QueryBlock signal="k8s" query={q}>{() => null}</QueryBlock><StaleMark /></>`, "QueryBlock")).toEqual([1, 0]);
    expect(signalAttrs("x.tsx", `<StaleMark>{null}</StaleMark>`, "StaleMark")).toEqual([0, 1]);
  });

  it("总览：应用、机器两张表与三个数（变更、最近出过的事不属于某一个信号）", () => {
    for (const name of ["HomeApps.tsx", "HomeMachines.tsx"]) {
      const f = path.join(SHELL, "_home", name);
      expect(signalAttrs(f, read(f), "QueryBlock"), name).toEqual([1, 0]);
    }
    expect(read(path.join(SHELL, "_home", "CalmHero.tsx"))).toContain("useSignalStale(");
  });

  it("日志柱图、错误列表与曲线", () => {
    const logs = path.join(SRC, "ui", "logs", "LogStrip.tsx");
    expect(signalAttrs(logs, read(logs), "QueryBlock")).toEqual([1, 0]);
    const errors = path.join(SHELL, "errors", "page.tsx");
    expect(signalAttrs(errors, read(errors), "QueryBlock")).toEqual([1, 0]);
  });

  it("服务详情三张图、节点与机器详情的仪表与图", () => {
    const svc = path.join(SHELL, "services", "[ns]", "[name]", "_parts", "ServiceCharts.tsx");
    expect(signalAttrs(svc, read(svc), "StaleMark")).toEqual([1, 0]);
    for (const file of ["MachineGauges.tsx", "MachineCharts.tsx"]) {
      const machine = path.join(SRC, "ui", "infra", file);
      expect(signalAttrs(machine, read(machine), "StaleMark")).toEqual([1, 0]);
    }
  });
});
