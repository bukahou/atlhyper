import { describe, expect, it } from "vitest";
import { maintenanceJa } from "@/i18n/locales/ui-maintenance-ja";
import { maintenanceZh } from "@/i18n/locales/ui-maintenance-zh";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import type { MaintenanceWindow } from "@/api/maintenance";
import { nowText, occurrenceText, scheduleText, scopeText } from "./window-text";

const reboot: MaintenanceWindow = {
  id: 1, name: "每周重启路由器", clusterId: "", namespace: "", subject: "", kind: "weekly", startsAt: null, endsAt: null,
  weekdays: [1], startTime: "07:00", durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: true, state: "upcoming",
  occurrence: { startsAt: "2026-12-27T22:00:00Z", endsAt: "2026-12-27T22:20:00Z" }, createdBy: "alice", createdAt: "2026-12-22T07:00:00Z", updatedAt: "2026-12-22T07:00:00Z",
};
const swap: MaintenanceWindow = {
  ...reboot, id: 2, name: "换交换机", kind: "once", weekdays: [], startTime: null, durationMinutes: null, timeZone: null,
  startsAt: "2027-01-10T01:00:00Z", endsAt: "2027-01-10T03:00:00Z", occurrence: { startsAt: "2027-01-10T01:00:00Z", endsAt: "2027-01-10T03:00:00Z" },
};
const now = new Date("2026-12-22T07:00:00Z");
const at = (viewer: string) => ({ viewer, now });

describe("scheduleText（什么时候，一眼看得懂的那句）", () => {
  const weekly = (x: Partial<MaintenanceWindow>, copy = maintenanceZh) => scheduleText({ ...reboot, ...x }, copy, at("Asia/Tokyo"));
  it("每周的：星期几、从几点到几点", () => {
    expect(weekly({})).toBe("每周一 07:00–07:20");
    expect(weekly({ weekdays: [0, 1, 3, 5] })).toBe("每周一、三、五、日 07:00–07:20");
    expect(weekly({ weekdays: [0, 1, 2, 3, 4, 5, 6] })).toBe("每天 07:00–07:20");
    expect(weekly({}, maintenanceJa)).toBe("毎週月曜 07:00–07:20");
    expect(weekly({ weekdays: [1, 3] }, maintenanceJa)).toBe("毎週月・水曜 07:00–07:20");
  });
  it("跨过午夜的写次日，满 24 小时的也是", () => {
    expect(weekly({ startTime: "23:50" })).toBe("每周一 23:50–次日 00:10");
    expect(weekly({ durationMinutes: 1440 })).toBe("每周一 07:00–次日 07:00");
    expect(weekly({ startTime: "23:00", durationMinutes: 60 })).toBe("每周一 23:00–次日 00:00");
  });
  it("一次性的：按看的人的时区写哪天几点", () => {
    expect(scheduleText(swap, maintenanceZh, at("Asia/Tokyo"))).toBe("2027-01-10（周日）10:00–12:00");
    expect(scheduleText({ ...swap, endsAt: "2027-01-10T16:00:00Z" }, maintenanceZh, at("Asia/Tokyo"))).toBe("2027-01-10（周日）10:00 – 2027-01-11（周一）01:00");
  });
});

describe("occurrenceText（这一次 / 下一次）", () => {
  it("看的人与时段同一个时区：只写一遍", () => {
    expect(occurrenceText(reboot, maintenanceZh, at("Asia/Tokyo"))).toEqual({ when: "12-28（周一）07:00–07:20", yours: null });
  });
  it("时区不同：时段那边的与看的人这边的都写，日期与星期各算各的", () => {
    expect(occurrenceText(reboot, maintenanceZh, at("America/New_York"))).toEqual({ when: "12-28（周一）07:00–07:20", yours: "你这边是 12-27（周日）17:00–17:20" });
    expect(occurrenceText(reboot, maintenanceJa, at("Europe/London"))?.yours).toBe("お使いの時間では 12-27（日）22:00–22:20");
  });
  it("时区名不同、钟面一样：不重复写", () => {
    expect(occurrenceText(reboot, maintenanceZh, at("Asia/Seoul"))?.yours).toBeNull();
  });
  it("一次性的只有看的人这边的时间；已结束、停用的没有", () => {
    expect(occurrenceText(swap, maintenanceZh, at("UTC"))).toEqual({ when: "2027-01-10（周日）01:00–03:00", yours: null });
    expect(occurrenceText({ ...reboot, state: "disabled", occurrence: null }, maintenanceZh, at("Asia/Tokyo"))).toBeNull();
  });
});

describe("scopeText（盖住哪些）", () => {
  const text = (clusterId: string, namespace: string, subject: string) => scopeText({ clusterId, namespace, subject }, maintenanceZh);
  it("各种组合都写成一句话", () => {
    expect(text("", "", "")).toBe("全部集群的全部对象");
    expect(text("prod", "", "")).toBe("集群 prod 的全部对象");
    expect(text("", "shop", "")).toBe("全部集群里 shop 命名空间的全部对象");
    expect(text("prod", "shop", "")).toBe("集群 prod 里 shop 命名空间的全部对象");
    expect(text("prod", "", "shop/deployment/api")).toBe("集群 prod 里的 shop/deployment/api");
    expect(text("", "shop", "shop/deployment/api")).toBe("全部集群里的 shop/deployment/api（命名空间须为 shop）");
  });
});

describe("nowText（最上面那条：现在在不在、下一次）", () => {
  const units = incidentsZh.duration;
  const active: MaintenanceWindow = { ...swap, state: "active", occurrence: { startsAt: "2026-12-22T06:50:00Z", endsAt: "2026-12-22T07:12:00Z" } };
  it("在时段里：几点结束、还剩多久；几条同时进行的都写", () => {
    const x = nowText([active, { ...active, id: 3, name: "升级" }, reboot], maintenanceZh, units, at("Asia/Tokyo"));
    expect(x).toEqual({ active: true, title: "正在维护时段里", lines: ["换交换机：到 16:12 结束，还剩 12 分钟", "升级：到 16:12 结束，还剩 12 分钟"] });
  });
  it("还剩多久按整分钟往多里算；不到一分钟也不写 0", () => {
    expect(nowText([active], maintenanceZh, units, { viewer: "Asia/Tokyo", now: new Date("2026-12-22T06:59:40Z") }).lines[0]).toContain("还剩 13 分钟");
    expect(nowText([active], maintenanceZh, units, { viewer: "Asia/Tokyo", now: new Date("2026-12-22T07:11:40Z") }).lines[0]).toContain("还剩 1 分钟");
    expect(nowText([active], maintenanceZh, units, { viewer: "Asia/Tokyo", now: new Date("2026-12-22T07:12:30Z") }).lines[0]).toContain("还剩 1 分钟");
  });
  it("结束在别的日子：带上日期", () => {
    const long: MaintenanceWindow = { ...active, occurrence: { startsAt: "2026-12-22T06:50:00Z", endsAt: "2026-12-22T17:00:00Z" } };
    expect(nowText([long], maintenanceZh, units, at("Asia/Tokyo")).lines[0]).toBe("换交换机：到 12-23（周三）02:00 结束，还剩 10 小时");
  });
  it("不在时段里：下一次是哪条、什么时候、多久以后", () => {
    expect(nowText([reboot, swap], maintenanceZh, units, at("Asia/Tokyo"))).toEqual({ active: false, title: "现在不在维护时段里", lines: ["下一次：每周重启路由器，12-28（周一）07:00–07:20（5 天后）"] });
    const far = nowText([reboot], maintenanceZh, units, at("America/New_York")).lines[0];
    expect(far).toBe("下一次：每周重启路由器，12-28（周一）07:00–07:20，你这边是 12-27（周日）17:00–17:20（5 天后）");
    expect(nowText([{ ...reboot, state: "disabled", occurrence: null }], maintenanceZh, units, at("Asia/Tokyo")).lines).toEqual(["后面也没有安排"]);
  });
});
