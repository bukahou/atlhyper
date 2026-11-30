import { describe, expect, it } from "vitest";
import { mockAuditPage } from "./page";

const ids = (r: ReturnType<typeof mockAuditPage>) => r.items.map((log) => log.id);
const all = { limit: 50, offset: 0 };

describe("mockAuditPage", () => {
  it("不筛选时返回全部", () => {
    const page = mockAuditPage(all);
    expect(page.total).toBe(6);
    expect(ids(page)).toEqual([1, 2, 3, 4, 5, 6]);
  });

  it("只看失败、只看操作、只看读取", () => {
    expect(ids(mockAuditPage({ ...all, success: false }))).toEqual([3, 6]);
    expect(ids(mockAuditPage({ ...all, kind: "operation" }))).toEqual([2, 4, 5]);
    expect(ids(mockAuditPage({ ...all, kind: "read" }))).toEqual([3]);
  });

  it("起点之后的才算；total 是筛选后的总数，items 只取一页", () => {
    expect(mockAuditPage({ ...all, since: new Date(Date.now() + 60_000).toISOString() }).total).toBe(0);
    const page = mockAuditPage({ limit: 2, offset: 2 });
    expect(page.total).toBe(6);
    expect(ids(page)).toEqual([3, 4]);
  });
});
