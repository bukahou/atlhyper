/** 工作负载的操作按钮：AtlHyper 自己的不给调副本数、换镜像，写明原因与去哪改，重启照旧；别的应用的照旧 */
import { paths } from "@/lib/paths";
import { OWN_WORKLOAD } from "./data/infra";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { signInAs } from "./support/viewer";

for (const viewer of ["operator", "admin"] as const) {
  test(`${viewer}：自己的工作负载只能重启，别的应用的照旧能改`, async ({ page, app, backend, t }) => {
    signInAs(backend, viewer);
    const actions = t.ui.ops.actions;
    await app.open(paths.resources("deployment", { namespace: "platform", name: OWN_WORKLOAD }));
    const drawer = page.getByRole("dialog");
    await expect(drawer.getByText(t.ui.credentials.own.workload)).toBeVisible();
    await expect(drawer.getByRole("button", { name: actions.restart, exact: true })).toBeVisible();
    for (const name of [actions.scale, actions.image]) await expect(drawer.getByRole("button", { name, exact: true })).toHaveCount(0);

    await app.open(paths.resources("deployment", { namespace: "shop", name: "web" }));
    for (const name of [actions.scale, actions.restart, actions.image]) await expect(drawer.getByRole("button", { name, exact: true })).toBeVisible();
    await expect(drawer.getByText(t.ui.credentials.own.workload)).toHaveCount(0);
  });
}

test("页面还没认出来时点了：后端拒绝，写明原因", async ({ page, app, backend, consoleErrors, t }) => {
  const o = t.ui.ops;
  backend.on("GET /api/v2/ops/preview", { kind: "deployment", action: "scale", facts: [], warnings: [], containers: [], argo: null, impact: null });
  backend.on("POST /api/v2/ops/deployments/scale", () => new Failure(409, { error: "own", code: "own_workload" }));
  await app.open(paths.resources("deployment", { namespace: "shop", name: "web" }));
  await page.getByRole("dialog").getByRole("button", { name: o.actions.scale }).click();
  await page.getByRole("spinbutton").fill("3");
  await page.getByRole("button", { name: o.confirm.scale, exact: true }).click();
  await expect(page.getByText(o.failed.ownWorkload)).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己会报那次 409
});
