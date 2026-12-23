/**
 * 刚装好：后端给出从什么时候才开始看这个集群（recordedSince / watchedSince）时，不把装之前那段说成「没有变更」「没有事件」；
 * 一直在看的（不带这一项）照旧说。
 */
import { paths } from "@/ui/paths";
import { changesData } from "../data/changes";
import { incidentsData } from "../data/incidents";
import { insightsData } from "../data/insights";
import { expect, test } from "../support/test";

const at = new Date(Date.now() - 10 * 60_000).toISOString();
const head = (text: string) => text.split("{at}").sort((a, b) => b.length - a.length)[0];

test("变更：首页、变更页写从什么时候开始看，不说没有变更", async ({ page, app, backend, t }) => {
  const none = { ...changesData["GET /api/v2/changes"]!, rows: [], total: 0, nextOffset: null };
  const s = t.ui.resources.changesPage;
  for (const path of [paths.home(), paths.changes()]) {
    backend.on("GET /api/v2/changes", { ...none, recordedSince: at });
    await app.open(path);
    await expect(page.getByText(head(t.ui.home.changes.emptySince), { exact: false }), path).toBeVisible();
    await expect(page.getByText(s.empty), path).toHaveCount(0);
  }
  backend.on("GET /api/v2/changes", none);
  await app.open(paths.changes());
  await expect(page.getByText(s.empty)).toBeVisible();
});

test("事件与首页简报：不说最近 7 天没有事件、不说一切正常", async ({ page, app, backend, t }) => {
  const overview = incidentsData["GET /api/v2/aiops/incidents/overview"]!;
  const quiet = { ...overview, watchedSince: at, active: 0, activeList: [], activeFirst: null, activeLead: null, last7d: 0, daily: overview.daily.map((d) => ({ ...d, warning: 0, critical: 0 })) };
  backend.on("GET /api/v2/aiops/incidents/overview", quiet);
  await app.open(paths.incidents());
  await expect(page.locator(".card").getByText(head(t.ui.incidents.daily.emptySince), { exact: false })).toBeVisible();
  await expect(page.locator(".card").getByText(t.ui.incidents.daily.empty)).toHaveCount(0);

  const brief = insightsData["GET /api/v2/overview/brief"]!;
  backend.on("GET /api/v2/overview/brief", { ...brief, state: "calm", pill: "learning", tone: "ok", incidentId: null, since: null, title: { code: "brief.calm_learning", params: { at } }, body: [{ code: "brief.quiet_since", params: { at } }] });
  await app.open(paths.home());
  await expect(page.getByText(t.ui.home.pill.learning, { exact: true })).toBeVisible();
  await expect(page.getByText(t.ui.home.pill.calmNoSince, { exact: true })).toHaveCount(0);
});
