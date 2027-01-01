import { AxiosError, type AxiosResponse } from "axios";
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { enNotifications } from "@/i18n/locales/notify-en";
import { jaNotifications } from "@/i18n/locales/notify-ja";
import { zhNotifications } from "@/i18n/locales/notify-zh";
import { notifyFailureReason, notifyFailureText, notifyWriteFailure } from "./notify-failure";

function httpError(status: number, body: unknown = {}): AxiosError {
  const response = { status, data: body } as AxiosResponse;
  return new AxiosError("request failed", "ERR_BAD_RESPONSE", undefined, undefined, response);
}

describe("notifyWriteFailure", () => {
  it.each([
    [409, "conflict"],
    [404, "notFound"],
    [400, "invalidInput"],
    [502, "sendFailed"],
    [500, "unknown"],
  ])("状态码 %i 归为 %s", (status, failure) => {
    expect(notifyWriteFailure(httpError(status))).toBe(failure);
  });

  it("不是 HTTP 错误（网络断开、代码抛错）一律归为 unknown", () => {
    expect(notifyWriteFailure(new Error("boom"))).toBe("unknown");
    expect(notifyWriteFailure(undefined)).toBe("unknown");
  });
});

const zh = zhNotifications.errors;
const en = enNotifications.errors;

describe("notifyFailureReason", () => {
  it("按原因代码、字段与参数写成各自的语言", () => {
    const range = httpError(400, { error: "通知设置不合规：groupWaitSeconds 须在 0–600 之间", field: "groupWaitSeconds", problem: "out_of_range", params: { min: 0, max: 600 } });
    expect(notifyFailureReason(range, zh)).toBe("分组等待（秒）要在 0–600 之间");
    expect(notifyFailureReason(range, en)).toBe("Group wait (seconds) must be from 0 to 600");
  });

  it("仍被引用：写出哪几条规则、默认策略在不在用", () => {
    const inUse = httpError(409, { error: "x", field: "id", problem: "receiver_in_use", params: { rules: ["生产高严重度"], defaultPolicy: true } });
    expect(notifyFailureReason(inUse, zh)).toBe("还在用它的：路由规则「生产高严重度」、默认策略");
    expect(notifyFailureReason(inUse, en)).toBe("still used by routing rule “生产高严重度”, the default policy");
  });

  it("测试发送失败：哪一类，带对方的原文", () => {
    const rejected = httpError(502, { error: "x", field: "receiver", problem: "send_rejected", params: { detail: "Slack HTTP 404: no_service" } });
    expect(notifyFailureReason(rejected, en)).toBe("rejected: Slack HTTP 404: no_service");
  });

  it("没有代码、代码不认识、不是 HTTP 错误时为空串，不把后端的原文当原因", () => {
    expect(notifyFailureReason(httpError(400, { error: "端口无效" }), en)).toBe("");
    expect(notifyFailureReason(httpError(400, { error: "x", field: "port", problem: "brand_new" }), en)).toBe("");
    expect(notifyFailureReason(httpError(500, "gateway timeout"), en)).toBe("");
    expect(notifyFailureReason(new Error("boom"), en)).toBe("");
  });

  it("后端的每个原因代码、每个字段名，三种语言都有说法", () => {
    const model = "../atlhyper_master/shared/model/";
    const codes = [...readFileSync(`${model}input_problem.go`, "utf8").matchAll(/Problem\w+ += "(\w+)"/g)].map((m) => m[1]).filter((code) => code !== "send_");
    const kinds = [...readFileSync("../atlhyper_master/notify/notifier/channel/send_error.go", "utf8").matchAll(/SendError\w+ += "(\w+)"/g)].map((m) => `send_${m[1]}`);
    const sources = ["notify_validation.go", "notify_receiver_validation.go"].map((f) => readFileSync(model + f, "utf8")).join("\n") + readFileSync("../atlhyper_master/detect/maintenance/request.go", "utf8");
    const fields = [...sources.matchAll(/(?:invalidNotify|fail|invalid)\("(\w+)"/g)].map((m) => m[1]);
    expect(codes.length).toBeGreaterThan(15);
    expect(kinds.length).toBeGreaterThan(4);
    expect(fields.length).toBeGreaterThan(30);
    for (const copy of [zh, jaNotifications.errors, en]) {
      expect([...codes, ...kinds].filter((code) => !copy.problems[code])).toEqual([]);
      expect(fields.filter((field) => !copy.fields[field])).toEqual([]);
    }
  });
});

describe("notifyFailureText", () => {
  it("知道是哪一项就附在提示语后面，不知道时只有提示语", () => {
    expect(notifyFailureText(httpError(409, { field: "name", problem: "name_taken" }), zh, "（{text}）")).toBe("操作被拒绝：名称重复或仍被引用（名称已经有人用了）");
    expect(notifyFailureText(httpError(409), zh, "（{text}）")).toBe("操作被拒绝：名称重复或仍被引用");
    expect(notifyFailureText(httpError(404, { error: "receiver not found" }), en, " ({text})")).toBe(en.notFound);
    expect(notifyFailureText(new Error("boom"), en, " ({text})")).toBe(en.unknown);
  });
});
