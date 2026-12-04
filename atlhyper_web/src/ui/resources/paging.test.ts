import { describe, expect, it } from "vitest";
import { KIND_PAGE, pageOf } from "./paging";

describe("资源清单分页", () => {
  it("一次显示一页，点「再显示」多一页；不足一页时不出按钮", () => {
    const rows = Array.from({ length: KIND_PAGE * 2 + 30 }, (_, i) => i);
    const first = pageOf(rows, KIND_PAGE);
    expect(first.rows).toHaveLength(KIND_PAGE);
    expect(first.next).toBe(KIND_PAGE);
    const second = pageOf(rows, KIND_PAGE * 2);
    expect(second.rows).toHaveLength(KIND_PAGE * 2);
    expect(second.next).toBe(30);
    expect(pageOf(rows, KIND_PAGE * 3)).toEqual({ rows, next: 0 });
    expect(pageOf([1, 2], KIND_PAGE)).toEqual({ rows: [1, 2], next: 0 });
  });
});
