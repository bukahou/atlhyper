import { describe, expect, it } from "vitest";
import { formatBytes } from "./format";

describe("formatBytes", () => {
  it("按 1024 进位，单位写 KiB / MiB / GiB（与 K8s 的 Mi / Gi 是同一个东西）", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(16 * 1024 ** 2)).toBe("16 MiB");
    expect(formatBytes(1.5 * 1024 ** 3)).toBe("1.5 GiB");
  });

  it("不到 1 字节的（每秒平均）、少了多少的（负数）、比最大的单位还大的，单位都写得出来", () => {
    expect(formatBytes(0.5)).toBe("0.5 B");
    expect(formatBytes(0.001)).toBe("0 B");
    expect(formatBytes(-1536)).toBe("-1.5 KiB");
    expect(formatBytes(2048 * 1024 ** 5)).toBe("2048 PiB");
  });
});
