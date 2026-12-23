import { AxiosError, type AxiosResponse } from "axios";
import { describe, expect, it } from "vitest";
import { zhNotifications } from "@/i18n/locales/notify-zh";
import { maintenanceZh } from "@/i18n/locales/ui-maintenance-zh";
import { maintenanceFailureText } from "./failure";

const zh = zhNotifications.errors;
const failed = (status: number, error: string, more: object = {}) => new AxiosError("x", undefined, undefined, undefined, { status, data: { error, ...more } } as AxiosResponse);

describe("maintenanceFailureText", () => {
  it("到上限、已经被删掉各说各的，不带后端原话；不合规的附上是哪一项", () => {
    expect(maintenanceFailureText(failed(409, "维护时段的条数已达上限"), maintenanceZh.failures, zh, "（{text}）")).toBe("条数到上限了，先删掉不用的");
    expect(maintenanceFailureText(failed(404, "维护时段不存在"), maintenanceZh.failures, zh, "（{text}）")).toBe("这条时段已经被删掉了");
    expect(maintenanceFailureText(failed(400, "维护时段不合规：时区名认不出", { field: "timeZone", problem: "format" }), maintenanceZh.failures, zh, "（{text}）")).toBe("填的内容不合规（时区的写法不对）");
    expect(maintenanceFailureText(new Error("断网"), maintenanceZh.failures, zh, "（{text}）")).toBe("操作失败，请稍后重试");
  });
});
