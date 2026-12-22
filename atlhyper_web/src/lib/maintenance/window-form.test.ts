import { describe, expect, it } from "vitest";
import { maintenanceJa } from "@/i18n/locales/ui-maintenance-ja";
import { maintenanceZh } from "@/i18n/locales/ui-maintenance-zh";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import type { MaintenanceLimits, MaintenanceWindow } from "@/api/maintenance";
import { draftFromWindow, draftProblems, durationChoices, exampleDraft, newWindowDraft, previewText, requestFromDraft, requestFromWindow, timeZoneChoices, toggleWeekday, type MaintenanceDraft } from "./window-form";

const limits: MaintenanceLimits = { maxWindows: 100, maxDurationMinutes: 1440, maxNameLength: 64 };
const now = new Date(2026, 11, 22, 16, 0);
const weekly: MaintenanceDraft = { ...newWindowDraft("Asia/Tokyo"), name: " 每周重启路由器 ", weekdays: [1], startTime: "07:00", durationMinutes: "20" };
const once: MaintenanceDraft = { ...newWindowDraft("Asia/Tokyo"), kind: "once", name: "换交换机", startsAtLocal: "2027-01-10T10:00", durationMinutes: "120" };
const saved: MaintenanceWindow = {
  id: 1, name: "每周重启路由器", clusterId: "prod", namespace: "", subject: "", kind: "weekly", startsAt: null, endsAt: null, weekdays: [1, 3], startTime: "07:00",
  durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: false, state: "disabled", occurrence: null, createdBy: "alice", createdAt: "2026-12-22T07:00:00Z", updatedAt: "2026-12-22T07:00:00Z",
};

describe("表单 → 请求体", () => {
  it("每周的：只带每周用的字段，去掉首尾空白", () => {
    expect(requestFromDraft(weekly)).toEqual({ name: "每周重启路由器", clusterId: "", namespace: "", subject: "", kind: "weekly", weekdays: [1], startTime: "07:00", durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: true });
  });
  it("一次性的：起止换成 UTC，不带每周用的字段", () => {
    const start = new Date(2027, 0, 10, 10, 0);
    expect(requestFromDraft(once)).toEqual({ name: "换交换机", clusterId: "", namespace: "", subject: "", kind: "once", startsAt: start.toISOString(), endsAt: new Date(start.getTime() + 120 * 60_000).toISOString(), enabled: true });
  });
  it("没填完的不给请求体", () => {
    expect(requestFromDraft({ ...weekly, durationMinutes: "" })).toBeNull();
    expect(requestFromDraft({ ...weekly, startTime: "" })).toBeNull();
    expect(requestFromDraft({ ...once, startsAtLocal: "" })).toBeNull();
  });
  it("改一条再原样存回去不变；停用的改完还是停用", () => {
    expect(requestFromDraft(draftFromWindow(saved, "UTC"))).toEqual(requestFromWindow(saved));
    const swap: MaintenanceWindow = { ...saved, kind: "once", weekdays: [], startTime: null, durationMinutes: null, timeZone: null, startsAt: "2027-01-10T01:00:00Z", endsAt: "2027-01-10T03:00:00Z" };
    const back = requestFromDraft(draftFromWindow(swap, "UTC"));
    expect(new Date(back?.startsAt ?? "").getTime()).toBe(Date.parse("2027-01-10T01:00:00Z"));
    expect(new Date(back?.endsAt ?? "").getTime()).toBe(Date.parse("2027-01-10T03:00:00Z"));
    expect(back?.enabled).toBe(false);
  });
  it("一次性的只改名字：起止原样（接口设的秒不丢）", () => {
    const swap: MaintenanceWindow = { ...saved, kind: "once", weekdays: [], startTime: null, durationMinutes: null, timeZone: null, startsAt: "2027-01-10T01:00:30Z", endsAt: "2027-01-10T03:00:45Z" };
    expect(requestFromDraft({ ...draftFromWindow(swap, "UTC"), name: "改过名" })).toMatchObject({ name: "改过名", startsAt: "2027-01-10T01:00:30Z", endsAt: "2027-01-10T03:00:45Z" });
    const moved = requestFromDraft({ ...draftFromWindow(swap, "UTC"), durationMinutes: "60" });
    expect(Date.parse(moved?.endsAt ?? "") - Date.parse(moved?.startsAt ?? "")).toBe(3_600_000);
  });
  it("停用 / 启用：整条照搬，只换开关；不带只读项", () => {
    expect(requestFromWindow(saved, true)).toEqual({ name: "每周重启路由器", clusterId: "prod", namespace: "", subject: "", kind: "weekly", weekdays: [1, 3], startTime: "07:00", durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: true });
  });
});

describe("draftProblems（写在那一项下面）", () => {
  const of = (x: Partial<MaintenanceDraft>, base = weekly, editing = false) => draftProblems({ ...base, ...x }, limits, now, editing);
  it("填好的没有问题", () => {
    expect(of({})).toEqual({});
    expect(of({}, once)).toEqual({});
  });
  it("每一项各自说", () => {
    expect(of({ name: " ", weekdays: [], startTime: "", durationMinutes: "" })).toEqual({ name: "nameRequired", weekdays: "weekdaysRequired", startTime: "startTimeRequired", duration: "durationInvalid" });
    expect(of({ startsAtLocal: "" }, once)).toEqual({ startsAt: "startsAtRequired" });
  });
  it("上限用后端给的；字数按字数，不按字节", () => {
    expect(of({ durationMinutes: "1441" }).duration).toBe("durationInvalid");
    expect(of({ durationMinutes: "1440" })).toEqual({});
    expect(draftProblems({ ...weekly, durationMinutes: "31" }, { ...limits, maxDurationMinutes: 30 }, now, false).duration).toBe("durationInvalid");
    for (const bad of ["0", "-5", "1.5", "abc"]) expect(of({ durationMinutes: bad }).duration).toBe("durationInvalid");
    expect(of({ name: "字".repeat(64) })).toEqual({});
    expect(of({ name: "字".repeat(65) }).name).toBe("nameTooLong");
    expect(draftProblems({ ...weekly, name: "四个字名" }, { ...limits, maxNameLength: 3 }, now, false).name).toBe("nameTooLong");
  });
  it("一次性的已经过去：新建时拦，改旧的不拦（已结束的还能改名）", () => {
    const past = { startsAtLocal: "2026-12-22T10:00", durationMinutes: "60" };
    expect(of(past, once).startsAt).toBe("alreadyOver");
    expect(of(past, once, true)).toEqual({});
    expect(of({ startsAtLocal: "2026-12-22T15:30", durationMinutes: "60" }, once)).toEqual({}); // 已经开始、还没结束
  });
});

describe("previewText（表单下面那一句）", () => {
  const zh = (x: MaintenanceDraft) => previewText(x, limits, maintenanceZh, incidentsZh.duration, now, false);
  it("照填的写成一句话", () => {
    expect(zh(weekly)).toEqual({ ok: true, text: "每周一 07:00 起 20 分钟，全部集群的全部对象" });
    expect(zh({ ...weekly, weekdays: [5, 1], clusterId: "prod", durationMinutes: "90" }).text).toBe("每周一、五 07:00 起 1 小时 30 分钟，集群 prod 的全部对象");
    expect(zh(once).text).toBe("2027-01-10（周日）10:00 起 2 小时，全部集群的全部对象");
    expect(previewText(weekly, limits, maintenanceJa, incidentsJa.duration, now, false).text).toBe("毎週月曜 07:00 から 20 分、すべてのクラスターのすべての対象");
  });
  it("没填完：写还差哪几项", () => {
    expect(zh(newWindowDraft("UTC"))).toEqual({ ok: false, text: "还差：名字、星期几、几点开始" });
  });
});

describe("表单里的选项", () => {
  it("星期几点一下选上、再点一下去掉", () => {
    expect(toggleWeekday([1], 3)).toEqual([1, 3]);
    expect(toggleWeekday([3, 1], 0)).toEqual([0, 1, 3]);
    expect(toggleWeekday([1, 3], 1)).toEqual([3]);
  });
  it("常用的时长不超过后端给的上限", () => {
    expect(durationChoices(limits)).toContain(20);
    expect(durationChoices({ ...limits, maxDurationMinutes: 30 })).toEqual([10, 20, 30]);
  });
  it("时区：一定有看的人的、UTC 与已经存下的", () => {
    const zones = timeZoneChoices("Asia/Tokyo", "Etc/GMT-9");
    expect(zones[0]).toBe("Asia/Tokyo");
    expect(zones).toContain("UTC");
    expect(zones).toContain("Etc/GMT-9");
    expect(new Set(zones).size).toBe(zones.length);
  });
  it("照例子新建：每周一 07:00、20 分钟", () => {
    expect(requestFromDraft(exampleDraft("Asia/Tokyo", "每周重启路由器"))).toMatchObject({ name: "每周重启路由器", weekdays: [1], startTime: "07:00", durationMinutes: 20 });
  });
});
