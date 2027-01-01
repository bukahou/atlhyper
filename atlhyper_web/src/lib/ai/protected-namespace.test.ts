import { describe, expect, it } from "vitest";
import { inertNamespaces } from "./protected-namespace";

describe("白名单里不会生效的命名空间", () => {
  const list = ["kube-*", "atlhyper", "atlhyper-*"];
  it("以 * 结尾的按前缀认，其余逐字比", () => {
    expect(inertNamespaces(["shop", "kube-system", "atlhyper", "atlhyper-dev", "atlhyperx", "kubeflow"], list)).toEqual(["kube-system", "atlhyper", "atlhyper-dev"]);
  });
  it("没有写命名空间（= 所有）时没有要提示的", () => {
    expect(inertNamespaces([], list)).toEqual([]);
  });
});
