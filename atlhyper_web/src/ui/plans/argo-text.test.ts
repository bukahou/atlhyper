import { describe, expect, it } from "vitest";
import type { ActionPlan } from "@/api/plans";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { opsZh } from "@/i18n/locales/ui-ops-zh";
import { argoLead } from "./argo-text";

type Argo = NonNullable<ActionPlan["argo"]>;
const argo = (over: Partial<Argo>): Argo => ({ app: "argocd/web", policyKnown: true, autoSync: false, selfHeal: false, blocked: false, reverted: false, gitEdits: [], repoUrl: "", path: "", ...over });

describe("argoLead", () => {
  const s = incidentsZh.plans.argo;
  it("拦下时按原因说：自动纠偏马上拉回 / 自动同步在 git 有新提交时改回", () => {
    expect(argoLead(argo({ blocked: true, autoSync: true, selfHeal: true }), s)).toContain("自动纠偏");
    const autoSync = argoLead(argo({ blocked: true, autoSync: true }), s);
    expect(autoSync).toContain("自动同步");
    expect(autoSync).not.toContain("自动纠偏");
  });
  it("没开自动同步：照常执行、下次同步改回；读不到策略：提醒；都不是：不说", () => {
    expect(argoLead(argo({ reverted: true }), s)).toContain("没开自动同步");
    expect(argoLead(argo({ policyKnown: false }), s)).toContain("读不到");
    expect(argoLead(argo({}), s)).toBe("");
  });
});

describe("argoLead · 资源页的操作弹窗", () => {
  const s = opsZh.argo;
  it("会被很快改回时说清楚（只提醒，不说不执行）", () => {
    const t = argoLead(argo({ blocked: true, autoSync: true }), s);
    expect(t).toContain("自动同步");
    expect(t).not.toContain("不执行");
  });
  it("重启这类不改清单的：说不会被改回", () => {
    expect(argoLead(argo({}), s)).toContain("不会被改回");
  });
});

