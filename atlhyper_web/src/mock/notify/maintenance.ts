/**
 * 维护时段的演示数据（没有 notify.manage 时整页展示，均为虚构）：正在进行、每周等下一次、停用、已结束各一条，先后与接口一致。
 */
import type { MaintenanceWindow } from "@/api/maintenance";

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;
const NOW = Date.now();
/** 相对打开页面那一刻的时刻，取整到分钟 */
const at = (ms: number) => new Date(Math.floor((NOW + ms) / MINUTE) * MINUTE).toISOString();

/** 下一个周一 07:00（Asia/Tokyo）= 周日 22:00 UTC */
function nextMondayMorning(): number {
  const start = new Date(NOW);
  start.setUTCHours(22, 0, 0, 0);
  start.setUTCDate(start.getUTCDate() + ((7 - start.getUTCDay()) % 7));
  return start.getTime() > NOW ? start.getTime() : start.getTime() + 7 * DAY;
}

const everywhere = { clusterId: "", namespace: "", subject: "" };
const weeklyOnly = { startsAt: null, endsAt: null, timeZone: "Asia/Tokyo" };
const onceOnly = { weekdays: [], startTime: null, durationMinutes: null, timeZone: null };
const by = (createdBy: string) => ({ createdBy, createdAt: at(-20 * DAY), updatedAt: at(-20 * DAY) });
const reboot = nextMondayMorning();

export const MOCK_MAINTENANCE_WINDOWS: MaintenanceWindow[] = [
  {
    id: 2, name: "Switch replacement", ...everywhere, clusterId: "staging", kind: "once", ...onceOnly, startsAt: at(-18 * MINUTE), endsAt: at(42 * MINUTE),
    enabled: true, state: "active", occurrence: { startsAt: at(-18 * MINUTE), endsAt: at(42 * MINUTE) }, ...by("alice"),
  },
  {
    id: 1, name: "Weekly router reboot", ...everywhere, kind: "weekly", ...weeklyOnly, weekdays: [1], startTime: "07:00", durationMinutes: 20,
    enabled: true, state: "upcoming", occurrence: { startsAt: new Date(reboot).toISOString(), endsAt: new Date(reboot + 20 * MINUTE).toISOString() }, ...by("alice"),
  },
  {
    id: 3, name: "Nightly batch", ...everywhere, clusterId: "prod", namespace: "batch", kind: "weekly", ...weeklyOnly, weekdays: [2, 4], startTime: "02:30", durationMinutes: 60,
    enabled: false, state: "disabled", occurrence: null, ...by("bob"),
  },
  {
    id: 4, name: "Database upgrade", ...everywhere, clusterId: "prod", subject: "shop/statefulset/orders-db", kind: "once", ...onceOnly, startsAt: at(-6 * DAY), endsAt: at(-6 * DAY + 90 * MINUTE),
    enabled: true, state: "ended", occurrence: null, ...by("bob"),
  },
];
