/** 链路页没选服务时：服务端的错在前并标红，只有调用方的问题的（AI 调工具被退回重来、4xx）排在后面、写明是哪一类 */
import { paths } from "@/ui/paths";
import { telemetryData } from "./data/telemetry";
import { expect, test } from "./support/test";

test("只有调用方的问题的链路写明是哪一类，不标成出错", async ({ page, app, backend, t }) => {
  const list = telemetryData["GET /api/v2/observe/traces"]({ query: new URLSearchParams("problems=true"), params: {}, body: undefined });
  const traces = list.data.traces.slice(0, 2);
  backend.on("GET /api/v2/observe/traces", { ...list, data: { ...list.data, traces: [{ ...traces[0], hasError: true }, { ...traces[1], traceId: `${"0".repeat(31)}1`, rootOperation: "invoke_agent incident_analysis", hasError: true, slowerThanUsual: false, errorClass: "client" }] } });
  await app.open(paths.traces());
  const s = t.ui.traces;
  const rows = page.getByRole("table", { name: s.list.title }).getByRole("link");
  await expect(rows.nth(0)).toContainText(s.list.error);
  await expect(rows.nth(1)).toContainText(t.ui.errors.classes.client);
  await expect(rows.nth(1)).not.toContainText(s.list.error);
  await expect(page.getByText(s.problems.hint)).toBeVisible();
});
