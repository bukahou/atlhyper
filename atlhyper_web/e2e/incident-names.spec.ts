/** 对象没有自己名字的（整个集群的错误日志）写成话，不把内部的写法露在页面上：总览、列表、事件页 */
import { LANGUAGES } from "@/i18n/language-preference";
import { paths } from "@/lib/paths";
import { ACTIVE_INCIDENT, activeIncident, chain, incidentDetail, incidentsData } from "./data/incidents";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";

const LIST = "GET /api/v2/aiops/incidents";
const web = activeIncident.impacted![0];
const logs = { ...web, incidentId: "inc-1003", subject: "_cluster/logs/global", subjectType: "logs", subjectNamespace: "", subjectName: "global", path: [{ entityKey: "_cluster/logs/global", edge: "", name: "global", environment: "", type: "logs" }, { entityKey: activeIncident.subject, edge: "logs_from", name: "checkout", environment: "", type: "service" }] };
const rows = chain.spread.rows;
const logsRow: Schemas["IncidentChain"]["spread"]["rows"][number] = { ...rows[rows.length - 1], lane: "", name: "global", type: "logs", shape: "band", metric: null, values: [], replicas: null, failures: 0, peakErrorPct: null, incidentId: logs.incidentId };

for (const language of LANGUAGES) {
  test.describe(language, () => {
    test.use({ language });

    test("跟着坏的是全集群的错误日志：写成话", async ({ page, app, backend, t }) => {
      const reply = incidentsData[LIST];
      const impacted = [logs, web];
      backend.on(LIST, (req) => {
        const list = reply(req);
        return { ...list, data: list.data.map((x) => (x.id === ACTIVE_INCIDENT ? { ...x, impacted } : x)) } as typeof list;
      });
      backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, impacted } as never);
      backend.on("GET /api/v2/aiops/incidents/{id}/chain", { ...chain, spread: { ...chain.spread, rows: [rows[0], logsRow, ...rows.slice(1)] } } as never);
      for (const path of [paths.home(), paths.incidents(), paths.incident(ACTIVE_INCIDENT)]) {
        await app.open(path);
        await expect(page.getByText(t.ui.what.clusterLogs).first(), path).toBeVisible();
        await expect(page.locator("body"), path).not.toContainText(/\bglobal\b/);
      }
    });
  });
}
