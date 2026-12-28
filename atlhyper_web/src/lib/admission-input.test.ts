import { AxiosError, type AxiosResponse } from "axios";
import { describe, expect, it } from "vitest";
import { admissionFailure } from "./admission-input";

const failed = (status: number, data: unknown) => new AxiosError("x", "ERR", undefined, undefined, { status, data } as AxiosResponse);

describe("admissionFailure", () => {
  it.each([
    [failed(409, { code: "applicant_changed" }), "changed", ""],
    [failed(404, { code: "not_found" }), "emailGone", ""],
    [failed(400, { code: "invalid_params", field: "email" }), "emailInvalid", ""],
    [failed(400, { code: "invalid_params", field: "role" }), "unknown", ""],
    [failed(409, { code: "preapproval_refused", reason: "member", name: "Alice (google)" }), "member", "Alice (google)"],
    [failed(409, { code: "preapproval_refused", reason: "listed" }), "listed", ""],
    [failed(500, undefined), "unknown", ""],
    [new Error("x"), "unknown", ""],
  ])("%#", (error, kind, name) => {
    expect(admissionFailure(error)).toEqual({ kind, name });
  });
});
