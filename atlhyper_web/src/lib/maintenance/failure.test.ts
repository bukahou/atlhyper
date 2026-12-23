import { AxiosError, type AxiosResponse } from "axios";
import { describe, expect, it } from "vitest";
import { maintenanceZh } from "@/i18n/locales/ui-maintenance-zh";
import { maintenanceFailureText } from "./failure";

const failed = (status: number, error: string) => new AxiosError("x", undefined, undefined, undefined, { status, data: { error } } as AxiosResponse);

describe("maintenanceFailureText", () => {
  it("到上限、已经被删掉各说各的，不带后端原话；不合规的附上是哪一项", () => {
    expect(maintenanceFailureText(failed(409, "维护时段的条数已达上限"), maintenanceZh.failures, "（{text}）")).toBe("条数到上限了，先删掉不用的");
    expect(maintenanceFailureText(failed(404, "维护时段不存在"), maintenanceZh.failures, "（{text}）")).toBe("这条时段已经被删掉了");
    expect(maintenanceFailureText(failed(400, "维护时段不合规：时区名认不出"), maintenanceZh.failures, "（{text}）")).toBe("填的内容不合规（维护时段不合规：时区名认不出）");
    expect(maintenanceFailureText(new Error("断网"), maintenanceZh.failures, "（{text}）")).toBe("操作失败，请稍后重试");
  });
});
