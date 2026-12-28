import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({
  getAdmissions: vi.fn(), approveApplicant: vi.fn(), rejectApplicant: vi.fn(), deleteApplicant: vi.fn(), preapproveEmail: vi.fn(), removePreapprovedEmail: vi.fn(),
}));
vi.mock("@/api/applicants", () => api);

import { admissionsQuery, approveApplicantMutation, deleteApplicantMutation, preapproveEmailMutation, rejectApplicantMutation, removePreapprovedEmailMutation } from "./admissions";
import { adminKeys } from "./keys";

beforeEach(() => {
  for (const call of Object.values(api)) call.mockReset();
});

describe("待批准的人与预先批准的邮箱", () => {
  it("管不了成员的不问", () => {
    expect(admissionsQuery(false).enabled).toBe(false);
    expect(admissionsQuery(true).enabled).toBe(true);
  });

  it.each([
    ["批准", () => approveApplicantMutation(), { userId: 2, seen: "waiting", role: 1 }, "approveApplicant"],
    ["拒绝", () => rejectApplicantMutation(), 2, "rejectApplicant"],
    ["删除", () => deleteApplicantMutation(), 2, "deleteApplicant"],
    ["加进名单", () => preapproveEmailMutation(), { email: "a@example.com", role: 1 }, "preapproveEmail"],
    ["去掉", () => removePreapprovedEmailMutation(), "a@example.com", "removePreapprovedEmail"],
  ] as const)("%s：成没成都重取这两栏与成员列表（没成多半是别人刚处理过）", async (_label, factory, variables, name) => {
    for (const outcome of [() => api[name].mockResolvedValue({ data: { message: "ok", data: { effect: "newcomer", name: "" } } }), () => api[name].mockRejectedValue(new Error("409"))]) {
      outcome();
      const client = new QueryClient();
      client.setQueryData(adminKeys.admissions(), {});
      client.setQueryData(adminKeys.users(), []);
      await client.getMutationCache().build(client, factory() as MutationOptions<unknown, Error, unknown>).execute(variables).catch(() => {});
      expect(api[name]).toHaveBeenCalledWith(variables);
      expect(client.getQueryState(adminKeys.admissions())?.isInvalidated).toBe(true);
      expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
    }
  });
});
