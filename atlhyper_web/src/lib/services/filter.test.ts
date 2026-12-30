import { describe, expect, it } from "vitest";
import type { ServiceApp, ServiceRow } from "@/api/observe-services";
import { shownApps, shownUntraced } from "./filter";

const row = (name: string, namespace: string, over: Partial<ServiceRow> = {}) => ({ name, namespace, environment: "", alsoServices: [], ...over }) as unknown as ServiceRow;
const app = (name: string, services: ServiceRow[]) => ({ app: name, services, total: { rps: 9 } }) as unknown as ServiceApp;
const apps = [app("shop", [row("shop-web", "shop"), row("shop-cart", "shop")]), app("", [row("petstore", "samples", { environment: "dev" })])];

describe("服务清单的筛选", () => {
  it("不筛时原样", () => expect(shownApps(apps, { text: "  ", namespace: "" })).toBe(apps));
  it("筛完空了的块不出现，剩下的块合计不变", () => {
    const got = shownApps(apps, { text: "CART", namespace: "" });
    expect(got.map((a) => a.services.map((r) => r.name))).toEqual([["shop-cart"]]);
    expect(got[0].total).toEqual({ rps: 9 });
  });
  it("几个词都要有，应用名、命名空间、环境也算", () => {
    expect(shownApps(apps, { text: "shop web", namespace: "" })).toHaveLength(1);
    expect(shownApps(apps, { text: "samples dev", namespace: "" })[0].services[0].name).toBe("petstore");
    expect(shownApps(apps, { text: "shop petstore", namespace: "" })).toHaveLength(0);
  });
  it("没有链路数据的：并在一行里的别的名字也找得到", () => {
    const rows = [row("redis", "infra", { alsoServices: ["redis-headless"] }), row("mail", "infra")];
    expect(shownUntraced(rows, { text: "headless", namespace: "" }).map((r) => r.name)).toEqual(["redis"]);
    expect(shownUntraced(rows, { text: "", namespace: "other" })).toEqual([]);
  });
});
