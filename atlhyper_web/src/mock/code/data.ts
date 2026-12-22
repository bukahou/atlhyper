/**
 * 设置 · 代码来源的演示数据（没有 code.read 时整页显示）：占位的服务与仓库
 */
import type { CodeSourceList } from "@/api/code";

const live = (revision: string, pods: number, basis: "image" | "resource" | "version") => ({
  pods,
  rolling: false,
  revisions: [{ revision, short: revision.slice(0, 7), pods, basis }],
});

export const MOCK_CODE_SOURCES: CodeSourceList = {
  data: [
    {
      namespace: "shop", service: "cart", environment: "", seen: true, state: "partial", missing: ["repo"],
      repo: "", repoUrl: "", repoHost: "", repoBasis: "", subdir: "", readable: "no_repo",
      live: live("abc1234", 1, "version"), registration: null, conflict: null, hints: ["image_annotation_missing", "vcs_attributes_missing"],
    },
    {
      namespace: "shop", service: "checkout", environment: "dev", seen: true, state: "found", missing: [],
      repo: "example-org/demo-app", repoUrl: "https://github.com/example-org/demo-app", repoHost: "github.com", repoBasis: "image", subdir: "", readable: "ok",
      live: live("0000000000000000000000000000000000000001", 2, "image"), registration: null, conflict: null, hints: [],
    },
    {
      namespace: "shop", service: "catalog", environment: "dev", seen: true, state: "found", missing: [],
      repo: "example-org/demo-app", repoUrl: "https://github.com/example-org/demo-app", repoHost: "github.com", repoBasis: "registration", subdir: "services/catalog", readable: "ok",
      live: live("0000002", 1, "version"),
      registration: { namespace: "shop", service: "catalog", environment: null, repo: "example-org/demo-app", subdir: "services/catalog", updatedAt: "2026-12-01T00:00:00Z" },
      conflict: null, hints: [],
    },
  ],
  summary: { services: 3, found: 2, partial: 1, none: 0, conflicts: 0 },
};
