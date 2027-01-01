/** 写了补充说明点「重新调查」，后台正好在查：这次的说明没有带上，要说出来，写的字留着，查完能接着用 */
import { ACTIVE_INCIDENT, investigation } from "./data/incidents";
import { incidentKinds } from "./data/incident-kinds";
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

const INVESTIGATION = "GET /api/v2/aiops/incidents/{id}/investigation";
const NOTE = "Checkout was scaled down by hand at noon.";

for (const alreadyRunning of [true, false]) {
  test(alreadyRunning ? "后台正好在查：说明没带上，写的字留到查完" : "开始查了：说明交出去了，不再留着", async ({ page, app, backend, t }) => {
    const words = t.ui.incidents.investigation;
    const notIncluded = t.ui.incidentPage.noteNotIncluded;
    let running = false;
    backend.on(INVESTIGATION, () => (running ? incidentKinds.running[INVESTIGATION] : investigation));
    backend.on("POST /api/v2/aiops/ai/analyze", () => {
      running = true;
      return { message: "ok", alreadyRunning };
    });
    const openDialog = async () => {
      const button = page.getByRole("button", { name: words.reinvestigate });
      if (!(await button.first().isVisible())) await page.locator("summary").filter({ hasText: t.ui.glance.folds.process }).first().click();
      await button.first().click();
    };
    const note = page.getByRole("textbox", { name: words.noteLabel });

    await app.open(paths.incident(ACTIVE_INCIDENT));
    await openDialog();
    await note.fill(NOTE);
    await page.getByRole("dialog").getByRole("button", { name: words.submit }).click();
    await expect(page.getByText(alreadyRunning ? notIncluded : words.submitted)).toBeVisible();
    await expect(page.getByText(alreadyRunning ? words.submitted : notIncluded)).toHaveCount(0);

    running = false;
    await expect(page.getByRole("button", { name: words.reinvestigate }).or(page.locator("summary").filter({ hasText: t.ui.glance.folds.process })).first()).toBeVisible({ timeout: 20_000 });
    if (!(await note.isVisible())) await openDialog();
    await expect(note).toHaveValue(alreadyRunning ? NOTE : "");
  });
}
