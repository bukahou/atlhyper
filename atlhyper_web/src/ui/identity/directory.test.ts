import { describe, expect, it } from "vitest";
import type { ServiceDirectoryView, ServiceIdentity } from "@/api/service-directory";
import { identityLookup } from "./directory";

const service = (over: Partial<ServiceIdentity>): ServiceIdentity => ({ namespace: "shop", name: "shop-api", environment: "prod", app: "shop", outside: false, short: "api", shared: false, initial: "A", color: 3, envGroup: "production", unlabeled: false, ...over });
const directory = (...services: ServiceIdentity[]): ServiceDirectoryView => ({ services, environments: [], production: "production" });

describe("identityLookup", () => {
  const find = identityLookup(directory(service({}), service({ environment: "dev", envGroup: "dev" }), service({ namespace: "bill", app: "bill", short: "shop-api", color: 0 }), service({ name: "solo", short: "solo", app: "solo" })));

  it("三样都知道时取那一个", () => {
    expect(find({ name: "shop-api", namespace: "shop", environment: "dev" })).toMatchObject({ short: "api", color: 3, envGroup: "dev", known: true });
  });

  it("不知道环境：同一个服务的几个环境样子一样，照样认得出，只是不说是哪个环境", () => {
    expect(find({ name: "shop-api", namespace: "shop" })).toMatchObject({ short: "api", color: 3, envGroup: "", known: true });
  });

  it("只知道名字：只有一个时就是它；两个应用里都有时不猜", () => {
    expect(find({ name: "solo" })).toMatchObject({ app: "solo", known: true });
    expect(find({ name: "shop-api" })).toMatchObject({ short: "shop-api", color: 0, known: false });
  });

  it("命名空间对不上（应用写的与 K8s 的不一样）时按名字认", () => {
    expect(find({ name: "solo", namespace: "elsewhere" })).toMatchObject({ app: "solo", known: true });
  });

  it("清单里没有、还没取到：写完整的名字，图标用它的头一个字", () => {
    expect(find({ name: "new-one" })).toMatchObject({ short: "new-one", initial: "N", color: 0, known: false });
    expect(identityLookup(undefined)({ name: "支付" }).initial).toBe("支");
  });
});
