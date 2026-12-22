import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { http } = vi.hoisted(() => ({ http: { get: vi.fn(), post: vi.fn(), put: vi.fn(), del: vi.fn() } }));
vi.mock("@/api/request", () => http);

import { deleteMaintenanceWindowMutation, maintenanceWindowsQuery, saveMaintenanceWindowMutation } from "./maintenance";
import { notifyKeys } from "./keys";

const limits = { maxWindows: 100, maxDurationMinutes: 1440, maxNameLength: 64 };
const input = { name: "每周重启路由器", clusterId: "", namespace: "", subject: "", kind: "weekly" as const, weekdays: [1], startTime: "07:00", durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: true };

describe("维护时段的取数与写操作", () => {
  beforeEach(() => {
    for (const f of Object.values(http)) f.mockReset().mockResolvedValue({ data: {} });
    http.get.mockResolvedValue({ data: { data: [{ id: 1 }], limits, total: 1 } });
  });

  it("列表连同填表要用的上限一起取；没有权限时不发请求", async () => {
    expect(await new QueryClient().fetchQuery(maintenanceWindowsQuery(true))).toEqual({ windows: [{ id: 1 }], limits });
    expect(maintenanceWindowsQuery(false).enabled).toBe(false);
  });
  it("新建用 POST，改（含停用、启用）用 PUT 整体替换，删用 DELETE", async () => {
    const client = new QueryClient();
    const run = <V>(options: object, variables: V) => client.getMutationCache().build(client, options as never).execute(variables as never);
    await run(saveMaintenanceWindowMutation(), { id: null, input });
    expect(http.post).toHaveBeenCalledWith("/api/v2/maintenance-windows", input);
    await run(saveMaintenanceWindowMutation(), { id: 7, input: { ...input, enabled: false } });
    expect(http.put).toHaveBeenCalledWith("/api/v2/maintenance-windows/7", { ...input, enabled: false });
    await run(deleteMaintenanceWindowMutation(), 7);
    expect(http.del).toHaveBeenCalledWith("/api/v2/maintenance-windows/7");
  });
  it("成功与失败都重取列表：那一条可能已经被别人删了、条数可能已经到上限", async () => {
    const client = new QueryClient();
    const again = vi.spyOn(client, "invalidateQueries");
    http.put.mockRejectedValue(new Error("404"));
    await expect(client.getMutationCache().build(client, saveMaintenanceWindowMutation() as never).execute({ id: 7, input } as never)).rejects.toThrow();
    expect(again).toHaveBeenCalledWith({ queryKey: notifyKeys.maintenanceWindows() });
  });
});
