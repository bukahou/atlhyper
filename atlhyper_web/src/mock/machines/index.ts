/** 设置里「外面的机器」的演示数据（没有 clusters.manage 时整页展示，均为虚构） */
import type { Machine, MachineList } from "@/api/machines";

const secondsAgo = (seconds: number) => new Date(Date.now() - seconds * 1000).toISOString();

const machine = (name: string, createdAt: string, over: Partial<Machine>): Machine => ({
  id: `demo-${name}`, name, os: "Ubuntu 24.04.1 LTS", cpuCores: 4, memoryBytes: 8 * 1024 ** 3, cpuPct: 12, memoryPct: 38, diskPct: 41, scripts: { own: 4, failed: 0, late: 0 }, containers: null, docker: "waiting", state: "ok", status: { tone: "ok", code: "ok" },
  lastSeenAt: secondsAgo(12), silentSince: null, model: "", lacks: { why: "", collect: [], measures: [] }, sometimesOff: false, collect: { logs: "warning", docker: true, files: [], apps: false, programs: true }, outdated: false, switching: false, oldInstall: false, officialPrograms: false, followsChanges: true, rerunCommand: "", program: { version: "demo-2", state: "current", why: "", canUpdate: false, update: null }, reads: [], createdAt, createdBy: "Demo Admin", tokenIssuedAt: createdAt, ...over,
});

export const MOCK_MACHINES: MachineList = {
  machines: [
    machine("demo-backup", "2026-12-02T03:00:00Z", { program: { version: "demo-1", state: "web", why: "", canUpdate: true, update: null }, collect: { logs: "warning", docker: false, files: ["/var/log/backup/*.log"], apps: false, programs: true } }),
    machine("demo-report", "2026-11-20T03:00:00Z", { tokenIssuedAt: "2026-12-18T03:00:00Z", state: "silent", cpuPct: null, memoryPct: null, lastSeenAt: secondsAgo(18 * 60), silentSince: secondsAgo(18 * 60) }),
    machine("demo-workstation", "2026-12-10T03:00:00Z", { state: "off", cpuPct: null, memoryPct: null, sometimesOff: true, lastSeenAt: secondsAgo(9 * 3600), silentSince: secondsAgo(9 * 3600) }),
  ],
  silent: 1, intake: "ready", publicUrl: "", silentAfterSeconds: 300,
  updates: { carried: "demo-2", signed: true, builtAt: "2026-12-28T03:00:00Z", auto: false, updatable: 1, running: 0, stoppedBy: [] },
};
