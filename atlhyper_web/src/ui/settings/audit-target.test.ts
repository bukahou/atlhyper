import { describe, expect, it } from "vitest";
import { auditTargetText } from "./audit-target";

const types = { deployment: "Deployment", node: "节点" };

describe("审计的「对象」一栏", () => {
  it("告警条件写条件名、事件写主体，编号放在后面；后端没给名字时照写编号", () => {
    expect(auditTargetText({ kind: "alert_condition", namespace: "", name: "cond-1" }, { name: "支付慢", subjectType: "" }, types)).toEqual({ main: "支付慢", id: "cond-1" });
    expect(auditTargetText({ kind: "incident_owner", namespace: "", name: "inc-1" }, { name: "shop/api", subjectType: "deployment" }, types)).toEqual({ main: "Deployment shop/api", id: "inc-1" });
    expect(auditTargetText({ kind: "incident_owner", namespace: "", name: "inc-2" }, undefined, types)).toEqual({ main: "inc-2", id: null });
    expect(auditTargetText({ kind: "deployment", namespace: "shop", name: "api" }, undefined, types)).toEqual({ main: "shop / api", id: null });
  });
});
