import { describe, expect, it } from "vitest";
import type { ServiceCodeSource } from "@/api/code";
import { filterSources, registrationItems } from "./code-sources";

const row = (service: string, environment: string, state: ServiceCodeSource["state"], repo = ""): ServiceCodeSource => ({
  namespace: "shop", service, environment, seen: true, state, missing: [], repo, repoUrl: repo ? `https://github.com/${repo}` : "", repoHost: "",
  repoBasis: "", subdir: "", readable: "no_repo", live: { pods: 0, rolling: false, revisions: [] }, registration: null, conflict: null, hints: [],
});

describe("筛选", () => {
  const rows = [row("checkout", "dev", "found", "example-org/shop"), row("gateway", "dev", "partial"), row("cart", "", "none")];
  it("只看缺的：去掉齐的", () => {
    expect(filterSources(rows, "", true).map((r) => r.service)).toEqual(["gateway", "cart"]);
  });
  it("搜服务名或仓库，不分大小写", () => {
    expect(filterSources(rows, "EXAMPLE-org", false).map((r) => r.service)).toEqual(["checkout"]);
    expect(filterSources(rows, "gate", false).map((r) => r.service)).toEqual(["gateway"]);
  });
});

describe("登记的各项", () => {
  const picked = [row("checkout", "dev", "partial"), row("checkout", "prod", "partial"), row("gateway", "dev", "none")];
  it("各环境都算：同一个服务名只留一项、环境为 null", () => {
    expect(registrationItems(picked, " example-org/shop ", "", "all")).toEqual([
      { namespace: "shop", service: "checkout", environment: null, repo: "example-org/shop", subdir: "" },
      { namespace: "shop", service: "gateway", environment: null, repo: "example-org/shop", subdir: "" },
    ]);
  });
  it("只对各自的环境：每个选中的一项", () => {
    expect(registrationItems(picked, "example-org/shop", "svc", "each").map((i) => `${i.service}@${i.environment}`)).toEqual(["checkout@dev", "checkout@prod", "gateway@dev"]);
  });
});
