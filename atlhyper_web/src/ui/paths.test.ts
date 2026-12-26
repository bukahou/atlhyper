import { describe, expect, it } from "vitest";
import { isInternalPath, paths, safeReturnPath } from "./paths";

describe("safeReturnPath", () => {
  it("事件列表：计划内那一行展开时写进地址，收起时不带参数", () => {
    expect(paths.incidents({ planned: true })).toBe("/incidents?planned=1");
    expect(paths.incidents({ planned: false })).toBe("/incidents");
    expect(paths.incidents()).toBe("/incidents");
  });
  it("站内地址原样回去", () => {
    expect(safeReturnPath("/settings/notify?tab=rule")).toBe("/settings/notify?tab=rule");
    expect(safeReturnPath("/")).toBe("/");
  });
  it("站外、协议相对、登录页本身与空值都回总览", () => {
    for (const raw of ["https://example.com/x", "//example.com", "/\\\\example.com", "/login", "/login?next=/", "", null, undefined]) {
      expect(safeReturnPath(raw)).toBe(paths.home());
    }
  });
  it("夹着控制字符的地址回总览（浏览器解析前会删掉制表符与换行，\"/\\t/evil\" 就成了 \"//evil\"）", () => {
    for (const raw of ["/\t/example.com", "/\n/example.com", "/\r/example.com", "/x\u0000y", "/x\u007f", "/a\\b"]) {
      expect(safeReturnPath(raw)).toBe(paths.home());
    }
    // 地址参数里的 %09 由 URLSearchParams 解成制表符后到这里
    expect(safeReturnPath(new URLSearchParams("next=/%09/example.com").get("next"))).toBe(paths.home());
  });
  it("登录地址带上要回去的地方", () => {
    expect(paths.login("/settings/ai")).toBe("/login?next=%2Fsettings%2Fai");
  });
});

describe("isInternalPath", () => {
  it("只有以 / 开头的本站地址算站内", () => {
    expect(isInternalPath("/services")).toBe(true);
    for (const raw of ["https://github.com/x", "//example.com", "/\\\\example.com", "mailto:a@example.com", "", "/\t/example.com", "/\n/example.com"]) {
      expect(isInternalPath(raw)).toBe(false);
    }
  });
});

describe("解析后路径以两条斜杠开头的不算站内", () => {
  it.each(["/.//example.com/x?q=1", "/%2e//example.com", "/incidents/..//example.com", "/a/b/../..//example.com", "/a/%2E%2e//example.com"])("%s", (raw) => {
    expect(isInternalPath(raw)).toBe(false);
    expect(safeReturnPath(raw)).toBe(paths.home());
  });
  it("路径中间的两条斜杠照旧算站内", () => {
    expect(isInternalPath("/services/a//b")).toBe(true);
  });
});

describe("带时间段跳到错误页、链路页", () => {
  it("没标环境的服务带空的 env，不分环境的不带", () => {
    expect(paths.traces({ name: "web", namespace: "shop", env: "" })).toBe("/traces?service=web&namespace=shop&env=");
    expect(paths.traces({ name: "web", namespace: undefined, env: undefined })).toBe("/traces?service=web");
  });
  const from = "2026-12-03T18:00:00Z";
  const to = "2026-12-04T00:00:00Z";
  it("错误页：服务、起止、只看服务端的", () => {
    expect(paths.errors({ name: "shop-web", namespace: "shop", env: "prod" }, { from, to, class: "server" })).toBe(
      "/errors?service=shop-web&namespace=shop&from=2026-12-03T18%3A00%3A00Z&to=2026-12-04T00%3A00%3A00Z&class=server&env=prod",
    );
  });
  it("一种错误的详情：起止；不带时只有指纹", () => {
    expect(paths.error("0123456789abcdef", { from, to })).toBe("/errors/0123456789abcdef?from=2026-12-03T18%3A00%3A00Z&to=2026-12-04T00%3A00%3A00Z");
    expect(paths.error("0123456789abcdef")).toBe("/errors/0123456789abcdef");
  });
  it("链路页：服务与起止；不带时与原来一样", () => {
    expect(paths.traces({ name: "shop-web", namespace: "shop", env: "prod" }, { from, to })).toBe("/traces?service=shop-web&namespace=shop&from=2026-12-03T18%3A00%3A00Z&to=2026-12-04T00%3A00%3A00Z&env=prod");
    expect(paths.traces({ name: "shop-web", namespace: "shop", env: "prod" })).toBe("/traces?service=shop-web&namespace=shop&env=prod");
    expect(paths.logs({ name: "shop-web", namespace: "shop", env: "prod" }, { from, to })).toBe("/logs?service=shop-web&namespace=shop&from=2026-12-03T18%3A00%3A00Z&to=2026-12-04T00%3A00%3A00Z&env=prod");
    expect(paths.logs({ name: "shop-web", namespace: "shop", env: "prod" })).toBe("/logs?service=shop-web&namespace=shop&env=prod");
    expect(paths.logs()).toBe("/logs");
    expect(paths.errors()).toBe("/errors");
    expect(paths.errors({ name: "a b", namespace: "shop", env: "prod" })).toBe("/errors?service=a+b&namespace=shop&env=prod");
  });
});

describe("paths.service", () => {
  it("页签与环境：不给环境时不带 env；给空串是未标环境", () => {
    expect(paths.service("shop", "checkout")).toBe("/services/shop/checkout");
    expect(paths.service("shop", "checkout", "runtime")).toBe("/services/shop/checkout?tab=runtime");
    expect(paths.service("shop", "checkout", undefined, "prod")).toBe("/services/shop/checkout?env=prod");
    expect(paths.service("shop", "checkout", "operations", "")).toBe("/services/shop/checkout?tab=operations&env=");
  });
});
