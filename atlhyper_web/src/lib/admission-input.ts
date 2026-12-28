/**
 * 批准、拒绝、预先批准没成的原因（纯函数）。看原因代码，不看后端文案。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

export type AdmissionFailure = "changed" | "emailGone" | "emailInvalid" | Schemas["PreapprovalFailure"]["reason"] | "unknown";

/** name 是库里用这个邮箱的那个人（member、rejected 时） */
export function admissionFailure(error: unknown): { kind: AdmissionFailure; name: string } {
  const plain = (kind: AdmissionFailure) => ({ kind, name: "" });
  if (!isAxiosError(error)) return plain("unknown");
  const body = (error.response?.data ?? {}) as Partial<Omit<Schemas["PreapprovalFailure"], "code">> & { code?: Schemas["ViewErrorCode"]; field?: string };
  switch (body.code) {
    case "applicant_changed":
      return plain("changed");
    case "not_found":
      return plain("emailGone");
    case "preapproval_refused":
      return { kind: body.reason ?? "unknown", name: body.name ?? "" };
    case "invalid_params":
      return plain(body.field === "email" ? "emailInvalid" : "unknown");
    default:
      return plain("unknown");
  }
}
