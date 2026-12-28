/**
 * 第一次用外部账号登录、要管理员批准的人，与预先批准的邮箱（都要 user.manage）
 */
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

type Schemas = components["schemas"];

/** GET /api/v2/user/applicants */
export function getAdmissions(signal?: AbortSignal) {
  return get<Schemas["AdmissionsResponse"]>("/api/v2/user/applicants", undefined, signal);
}

/** 批准一个人、给他等级（给管理员要刚确认过是本人）。POST /api/v2/user/applicants/approve */
export function approveApplicant(data: Schemas["ApproveApplicantRequest"]) {
  return post<Schemas["MessageResponse"]>("/api/v2/user/applicants/approve", data);
}

/** POST /api/v2/user/applicants/reject */
export function rejectApplicant(userId: number) {
  return post<Schemas["MessageResponse"]>("/api/v2/user/applicants/reject", { userId } satisfies Schemas["UserIDRequest"]);
}

/** 删掉一个没通过的：他再来是一次新的申请。POST /api/v2/user/applicants/delete */
export function deleteApplicant(userId: number) {
  return post<Schemas["MessageResponse"]>("/api/v2/user/applicants/delete", { userId } satisfies Schemas["UserIDRequest"]);
}

/** 预先批准一个邮箱（给管理员要刚确认过是本人）。POST /api/v2/user/preapproved/add */
export function preapproveEmail(data: Schemas["PreapproveRequest"]) {
  return post<Schemas["PreapprovalAddedResponse"]>("/api/v2/user/preapproved/add", data);
}

/** POST /api/v2/user/preapproved/remove */
export function removePreapprovedEmail(email: string) {
  return post<Schemas["MessageResponse"]>("/api/v2/user/preapproved/remove", { email } satisfies Schemas["PreapprovedEmailRequest"]);
}
