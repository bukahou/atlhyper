import { AxiosError, type AxiosResponse } from "axios";
import { describe, expect, it } from "vitest";
import { fieldProblemOf } from "./field-problem";

const respond = (status: number, data: unknown) => {
  const err = new AxiosError("x");
  err.response = { status, data } as AxiosResponse;
  return err;
};

describe("fieldProblemOf", () => {
  it("400 带 field 与 problem：取出参数", () => {
    expect(fieldProblemOf(respond(400, { code: "invalid_params", field: "failAfter", problem: "out_of_range", params: { min: 1, max: 10 } }))).toEqual({
      field: "failAfter",
      problem: "out_of_range",
      params: { min: 1, max: 10 },
    });
  });
  it("没有 params 给空对象", () => {
    expect(fieldProblemOf(respond(400, { field: "path", problem: "bad_char" }))?.params).toEqual({});
  });
  it("只有 code 的 400、其它状态、不是请求错误：null", () => {
    expect(fieldProblemOf(respond(400, { code: "invalid_params", error: "x" }))).toBeNull();
    expect(fieldProblemOf(respond(404, { field: "path", problem: "bad_char" }))).toBeNull();
    expect(fieldProblemOf(new Error("x"))).toBeNull();
  });
});
