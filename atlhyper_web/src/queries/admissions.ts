/**
 * 谁在等批准、谁没有通过、预先批准了哪些邮箱（成员页），侧栏与设置导航上的个数也从它来。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { approveApplicant, deleteApplicant, getAdmissions, preapproveEmail, rejectApplicant, removePreapprovedEmail } from "@/api/applicants";
import type { components } from "@/types/api.gen";
import { adminKeys } from "./keys";
import { REFRESH } from "./refresh";

export type Admissions = components["schemas"]["AdmissionsResponse"]["data"];
export type ApplicantView = components["schemas"]["ApplicantView"];
export type PreapprovalAdded = components["schemas"]["PreapprovalAddedResponse"]["data"];

/** 需要 user.manage。有人来申请不另发通知，靠它定时问 */
export function admissionsQuery(canManageUsers: boolean) {
  return queryOptions({
    queryKey: adminKeys.admissions(),
    queryFn: async ({ signal }) => (await getAdmissions(signal)).data.data,
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.fast,
    enabled: canManageUsers,
  });
}

/** 批准之后他是成员；没成也重取：多半是别人刚处理过 */
function refetchBoth(client: QueryClient): void {
  void client.invalidateQueries({ queryKey: adminKeys.admissions() });
  void client.invalidateQueries({ queryKey: adminKeys.users() });
}

const settled = { onSettled: (_data: unknown, _error: unknown, _variables: unknown, _result: unknown, context: { client: QueryClient }) => refetchBoth(context.client) };

export function approveApplicantMutation() {
  return mutationOptions({ mutationFn: (request: Parameters<typeof approveApplicant>[0]) => approveApplicant(request), ...settled });
}

export function rejectApplicantMutation() {
  return mutationOptions({ mutationFn: (userId: number) => rejectApplicant(userId), ...settled });
}

export function deleteApplicantMutation() {
  return mutationOptions({ mutationFn: (userId: number) => deleteApplicant(userId), ...settled });
}

/** 交回对库里已有的人意味着什么 */
export function preapproveEmailMutation() {
  return mutationOptions({ mutationFn: async (request: Parameters<typeof preapproveEmail>[0]) => (await preapproveEmail(request)).data.data, ...settled });
}

export function removePreapprovedEmailMutation() {
  return mutationOptions({ mutationFn: (email: string) => removePreapprovedEmail(email), ...settled });
}
