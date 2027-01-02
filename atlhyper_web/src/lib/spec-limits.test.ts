/**
 * 页面先拦一道的几处上限，与接口规格写的同一个数（规格与主控实际校验的一致由 Go 那边的测试核对）。
 */
import { describe, expect, it } from "vitest";
import { MAX_ITEMS } from "@/app/(next)/(shell)/settings/code/_parts/RegisterModal";
import { DETAIL_LONGEST_MS } from "@/app/(next)/(shell)/services/[ns]/[name]/_parts/service-history";
import { CLUSTER_DESCRIPTION_MAX_CHARS, CLUSTER_ID_MAX_LENGTH, CLUSTER_NAME_MAX_CHARS } from "@/lib/cluster-registry-input";
import { API_TOKEN_NAME_MAX_CHARS, SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS, SERVICE_ACCOUNT_NAME_MAX_LENGTH, SERVICE_ACCOUNT_NAME_MIN_LENGTH } from "@/lib/members/service-account-input";
import { NOTIFY_POLICY_RANGES } from "@/lib/notify/notify-policy-input";
import { SILENCE_COMMENT_MAX_CHARS, SILENCE_MAX_DURATION_MS } from "@/lib/notify/notify-silence-input";
import { CHANGES_KEPT_MS } from "@/queries/changes";
import { MAX_SEARCH_QUERY } from "@/queries/search";
import { parameterInSpec, propertyInSpec } from "../../e2e/support/spec";

const DAY_MS = 86_400_000;
/** 说明里写的「最多 30 天」 */
const daysIn = (schema: { description?: string }) => Number(/最多 (\d+) 天/.exec(schema.description ?? "")?.[1]) * DAY_MS;

describe("页面抄了一份的上限与规格同一个数", () => {
  it("通知策略的取值范围；规则里同名的三项也是这个范围", () => {
    for (const [field, range] of Object.entries(NOTIFY_POLICY_RANGES)) {
      const { minimum, maximum } = propertyInSpec("NotifyUpdateNotifyPolicyRequest", field);
      expect({ min: minimum, max: maximum }, field).toEqual(range);
    }
    for (const field of ["groupWaitSeconds", "groupIntervalSeconds", "repeatIntervalSeconds"] as const) {
      const { minimum, maximum } = propertyInSpec("NotifyRuleRequest", field);
      expect({ min: minimum, max: maximum }, field).toEqual(NOTIFY_POLICY_RANGES[field]);
    }
  });

  it("静默的时长与备注", () => {
    expect(daysIn(propertyInSpec("NotifyCreateNotifySilenceRequest", "endsAt"))).toBe(SILENCE_MAX_DURATION_MS);
    expect(propertyInSpec("NotifyCreateNotifySilenceRequest", "comment").maxLength).toBe(SILENCE_COMMENT_MAX_CHARS);
  });

  it("集群登记", () => {
    expect(propertyInSpec("ClusterRegistration", "clusterId").maxLength).toBe(CLUSTER_ID_MAX_LENGTH);
    for (const schema of ["ClusterRegistration", "ClusterProfile"]) {
      expect(propertyInSpec(schema, "name").maxLength, schema).toBe(CLUSTER_NAME_MAX_CHARS);
      expect(propertyInSpec(schema, "description").maxLength, schema).toBe(CLUSTER_DESCRIPTION_MAX_CHARS);
    }
  });

  it("服务账号与令牌", () => {
    // 第一个字符另写，所以是 {2,31}
    const [, min, max] = /\{(\d+),(\d+)\}\$$/.exec(propertyInSpec("CreateServiceAccountRequest", "name").pattern ?? "") ?? [];
    expect([Number(min) + 1, Number(max) + 1]).toEqual([SERVICE_ACCOUNT_NAME_MIN_LENGTH, SERVICE_ACCOUNT_NAME_MAX_LENGTH]);
    expect(propertyInSpec("CreateServiceAccountRequest", "displayName").maxLength).toBe(SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS);
    expect(propertyInSpec("IssueAPITokenRequest", "name").maxLength).toBe(API_TOKEN_NAME_MAX_CHARS);
  });

  it("一次登记几个服务、搜几个字、服务详情与变更最长看多久", () => {
    expect(propertyInSpec("CodeRegistrationRequest", "items").maxItems).toBe(MAX_ITEMS);
    expect(parameterInSpec("/api/v2/search", "q").schema.maxLength).toBe(MAX_SEARCH_QUERY);
    expect(daysIn(parameterInSpec("/api/v2/observe/services/{namespace}/{name}", "to"))).toBe(DETAIL_LONGEST_MS);
    expect(daysIn(parameterInSpec("/api/v2/changes", "to"))).toBe(CHANGES_KEPT_MS);
  });
});
