import { describe, expect, it } from "vitest";
import { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { paths } from "@/lib/paths";
import { ownerHref } from "./owner-href";

describe("ownerHref", () => {
  const at = (kind: string) => ownerHref({ kind, namespace: "shop", name: "x" }, resourcesZh.kinds);
  it("只给打得开的页面：没有清单的类型不给链接", () => {
    expect(at("deployment")).toBe(paths.resources("deployment", { namespace: "shop", name: "x" }));
    expect(at("node")).toBe(paths.node("x"));
    expect(at("replicaset")).toBeNull();
    expect(at("database")).toBeNull();
    expect(at("constructor")).toBeNull();
  });
});
