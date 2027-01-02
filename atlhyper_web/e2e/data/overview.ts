/** 总览的应用与机器两张表。homeApps* 是主控的代码算出来的（api/query/infra/web_fixture_machines_test.go 守着） */
import type { Handlers, Schemas } from "../support/routes";
import apps from "./generated/home-apps.json";
import troubledApps from "./generated/home-apps-trouble.json";
import volumes from "./generated/machine-volumes.json";
import { services } from "./services";
import { ago, HOUR, lastHour } from "./time";

const appsOf = (a: unknown): Schemas["HomeApps"] => ({ ...(a as Schemas["HomeApps"]), window: lastHour });
export const homeApps = appsOf(apps);
export const homeAppsTrouble = appsOf(troubledApps);

const machine = (name: string, more: Partial<Schemas["HomeMachine"]> = {}): Schemas["HomeMachine"] => ({
  name, outside: false, cpuPending: false, cpuPct: 24, memoryPct: 43, diskPct: 24, diskTone: "ok", health: null, namedVolume: null, status: { tone: "ok", code: "ok" }, system: [], state: "", silentSince: null, ...more,
});

const bad = services.filter((x) => x.status.tone === "crit" || x.status.tone === "warn");

export const overviewData = {
  "GET /api/v2/overview/apps": {
    window: lastHour,
    fine: services.length - bad.length,
    apps: [{
      app: "shop", outside: false, envGroup: "production", environments: ["production"], rps: services[0].rps, p95Ms: services[0].p95Ms, entries: [services[0].name],
      services: services.map(({ namespace, name, environment, status }) => ({ namespace, name, environment, status })),
      tone: bad.some((x) => x.status.tone === "crit") ? "crit" : bad.length > 0 ? "warn" : "ok", troubled: bad.length, unknown: 0,
    }],
  },
  "GET /api/v2/overview/machines": {
    nodesMissing: false,
    machines: [
      machine("node-2", { namedVolume: volumes["node-2"].find((v) => v.mount === "/data") as Schemas["NodeVolume"], memoryPct: 91, status: { tone: "warn", code: "memory_tight" } }),
      machine("node-1"),
      machine("node-3", { cpuPct: null, cpuPending: true }),
      machine("edge-1", { outside: true, state: "ok", cpuPct: 9, memoryPct: 52, diskPct: 20 }),
      machine("laptop", { outside: true, state: "off", silentSince: ago(3 * HOUR), cpuPct: null, memoryPct: null, status: { tone: "unknown", code: "unknown" } }),
    ],
  },
} satisfies Handlers;
