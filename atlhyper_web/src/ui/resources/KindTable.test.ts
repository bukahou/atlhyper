import { describe, expect, it } from "vitest";
import { paths } from "@/ui/paths";
import { parseOpenParam } from "./KindTable";

describe("详情抽屉的地址参数", () => {
  it("带命名空间的对象写成 namespace/name，集群级对象只有 name", () => {
    expect(paths.resources("deployment", { namespace: "shop", name: "checkout" })).toBe("/next/infra/resources/deployment?open=shop%2Fcheckout");
    expect(paths.resources("persistentvolume", { namespace: "", name: "pv-a" })).toBe("/next/infra/resources/persistentvolume?open=pv-a");
    expect(paths.resources("pod")).toBe("/next/infra/resources/pod");
  });

  it("读回来与写进去的一致；没有参数时不打开", () => {
    expect(parseOpenParam("shop/checkout")).toEqual({ namespace: "shop", name: "checkout" });
    expect(parseOpenParam("pv-a")).toEqual({ namespace: "", name: "pv-a" });
    expect(parseOpenParam(null)).toBeNull();
    expect(parseOpenParam("")).toBeNull();
  });
});
